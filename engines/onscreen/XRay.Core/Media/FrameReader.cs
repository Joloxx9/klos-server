using System.Globalization;
using System.Runtime.CompilerServices;
using System.Threading.Channels;
using XRay.Core.Imaging;

namespace XRay.Core.Media;

/// <summary>Which frames of a title to look at.</summary>
public enum FrameChoice
{
    /// <summary>The frames stored as complete pictures. Nothing else is decoded, which is several times faster.</summary>
    Keyframes,

    /// <summary>One every <see cref="FrameReader.Interval"/> seconds, which means decoding everything.</summary>
    Steady
}

/// <summary>Reads a title once, yielding frames a few seconds apart.</summary>
public sealed class FrameReader(FfmpegOptions options)
{
    private const string TimePrefix = "xray-time ";
    private const int ProbeWindows = 4;
    private const int ProbeSeconds = 60;

    /// <summary>Keyframes further apart than this on average miss too many short shots. Encoders often use 5 s.</summary>
    public double MaxKeyframeSpacing { get; init; } = 4;

    /// <summary>Seconds between frames when keyframes are too far apart.</summary>
    public double Interval { get; init; } = 2;

    /// <summary>Looks at a few stretches of the file to see how often it has keyframes.</summary>
    public async Task<FrameChoice> ChooseAsync(string mediaPath, double duration, CancellationToken cancellationToken)
    {
        var length = Math.Min(ProbeSeconds, duration / (ProbeWindows + 1));
        var windows = Enumerable.Range(1, ProbeWindows)
            .Select(i => duration * i / (ProbeWindows + 1))
            .Select(start => new TimeRange(start, start + length))
            .ToList();
        var intervals = windows.Select(w => string.Create(CultureInfo.InvariantCulture, $"{w.Start:F3}%{w.End:F3}"));
        await using var process = FfmpegProcess.Start(
            options.FfprobePath,
            [
                "-v", "error", "-select_streams", "V:0", "-show_entries", "packet=pts_time,flags", "-of", "csv=p=0",
                "-read_intervals", string.Join(',', intervals), MediaInput.Of(mediaPath)
            ]);
        var keyframes = 0;
        while (await process.Text.ReadLineAsync(cancellationToken).ConfigureAwait(false) is { } line)
        {
            // Reading starts at the keyframe before each window, which would otherwise count too.
            if (line.Split(',') is [var time, var flags, ..]
                && flags.StartsWith('K')
                && double.TryParse(time, CultureInfo.InvariantCulture, out var seconds)
                && windows.Exists(w => w.Contains(seconds)))
            {
                keyframes++;
            }
        }

        await process.EnsureSuccessAsync(cancellationToken).ConfigureAwait(false);
        return keyframes * MaxKeyframeSpacing >= length * ProbeWindows ? FrameChoice.Keyframes : FrameChoice.Steady;
    }

    /// <summary>Yields frames in order from <paramref name="start"/>. A truncated file may end early; that is not an error.</summary>
    public async IAsyncEnumerable<RgbFrame> ReadAsync(
        string mediaPath,
        FrameChoice choice,
        double start,
        int width,
        int height,
        [EnumeratorCancellation] CancellationToken cancellationToken)
    {
        List<string> input = [];
        if (choice == FrameChoice.Keyframes)
        {
            input.AddRange(["-skip_frame", "nokey"]);
        }

        if (start > 0)
        {
            input.AddRange(["-ss", start.ToString("F3", CultureInfo.InvariantCulture)]);
        }

        var filter = $"{options.ScaleFilter(width, height)},setsar=1";
        if (choice == FrameChoice.Steady)
        {
            // Unlike the fps filter, this keeps each frame's real time.
            filter = string.Create(CultureInfo.InvariantCulture, $"select='isnan(prev_selected_t)+gte(t-prev_selected_t,{Interval - 0.001:F3})',{filter}");
        }

        var arguments = FfmpegProcess.DecodeArguments(options, mediaPath, input);
        arguments.AddRange(["-vf", filter, "-fps_mode", "passthrough"]);

        // Raw video carries no times, so ffmpeg writes each frame's separately.
        arguments.AddRange(["-stats_enc_pre", "pipe:2", "-stats_enc_pre_fmt", TimePrefix + "{t}"]);
        arguments.AddRange(["-pix_fmt", "rgb24", "-f", "rawvideo", "-"]);

        var times = Channel.CreateUnbounded<double>();
        await using var process = FfmpegProcess.Start(options.FfmpegPath, arguments, line => TakeTime(line, times.Writer), () => times.Writer.TryComplete());
        while (true)
        {
            var pixels = new byte[width * height * 3];
            var read = await process.Binary.ReadAtLeastAsync(pixels, pixels.Length, throwOnEndOfStream: false, cancellationToken).ConfigureAwait(false);
            if (read < pixels.Length)
            {
                // Distinguishes the end of the file (exit code 0) from a decode failure.
                await process.EnsureSuccessAsync(cancellationToken).ConfigureAwait(false);
                yield break;
            }

            if (!await times.Reader.WaitToReadAsync(cancellationToken).ConfigureAwait(false) || !times.Reader.TryRead(out var time))
            {
                throw new InvalidDataException("ffmpeg did not report the time of a frame.");
            }

            yield return new RgbFrame(width, height, pixels, start + time);
        }
    }

    private static bool TakeTime(string line, ChannelWriter<double> times)
        => line.IndexOf(TimePrefix, StringComparison.Ordinal) is >= 0 and var at // An error may share the line.
            && double.TryParse(line.AsSpan(at + TimePrefix.Length), CultureInfo.InvariantCulture, out var time)
            && times.TryWrite(time);
}
