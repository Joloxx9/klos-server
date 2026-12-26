using System.Globalization;
using System.Text.Json;

namespace XRay.Core.Media;

/// <summary>The facts about a video the pipeline needs up front.</summary>
public sealed record VideoInfo(double Duration, int Width, int Height)
{
    public static async Task<VideoInfo> ProbeAsync(FfmpegOptions options, string mediaPath, CancellationToken cancellationToken)
    {
        await using var process = FfmpegProcess.Start(
            options.FfprobePath,
            [
                "-v", "error", "-select_streams", "V:0",
                "-show_entries", "stream=width,height,sample_aspect_ratio:stream_side_data=rotation:format=duration",
                "-of", "json", MediaInput.Of(mediaPath)
            ]);
        var json = await process.Text.ReadToEndAsync(cancellationToken).ConfigureAwait(false);
        await process.EnsureSuccessAsync(cancellationToken).ConfigureAwait(false);
        return Parse(json);
    }

    internal static VideoInfo Parse(string json)
    {
        using var document = JsonDocument.Parse(json);
        var root = document.RootElement;
        if (!root.TryGetProperty("streams", out var streams) || streams.GetArrayLength() == 0)
        {
            throw new InvalidDataException("The file has no video stream.");
        }

        if (!root.TryGetProperty("format", out var format)
            || !format.TryGetProperty("duration", out var durationText)
            || !double.TryParse(durationText.GetString(), CultureInfo.InvariantCulture, out var duration)
            || duration <= 0)
        {
            throw new InvalidDataException("The file's duration is unknown.");
        }

        var stream = streams[0];
        double width = stream.GetProperty("width").GetInt32();
        double height = stream.GetProperty("height").GetInt32();

        // Anamorphic video (most DVDs) has non-square pixels; faces must be un-squashed before recognition.
        if (stream.TryGetProperty("sample_aspect_ratio", out var sar)
            && sar.GetString()?.Split(':') is [var numerator, var denominator]
            && double.TryParse(numerator, CultureInfo.InvariantCulture, out var n)
            && double.TryParse(denominator, CultureInfo.InvariantCulture, out var d)
            && n > 0 && d > 0)
        {
            width *= n / d;
        }

        // ffmpeg applies display rotation while decoding, so a quarter turn swaps the output size.
        if (stream.TryGetProperty("side_data_list", out var sideData))
        {
            foreach (var entry in sideData.EnumerateArray())
            {
                if (entry.TryGetProperty("rotation", out var rotation) && Math.Abs(rotation.GetDouble()) % 180 == 90)
                {
                    (width, height) = (height, width);
                }
            }
        }

        return new VideoInfo(duration, (int)Math.Round(width), (int)Math.Round(height));
    }

    /// <summary>Even output size no wider than <paramref name="maxWidth"/>, never enlarged.</summary>
    public (int Width, int Height) FitWidth(int maxWidth)
    {
        var scale = Math.Min(1.0, (double)maxWidth / Width);
        return (Math.Max(2, (int)(Width * scale) / 2 * 2), Math.Max(2, (int)(Height * scale) / 2 * 2));
    }
}
