using System.Text.Json;
using Microsoft.Extensions.Logging;
using XRay.Core;
using XRay.Core.Faces;
using XRay.Core.Media;
using XRay.Core.Models;

// Works out who is on screen in one video, on an Intel GPU, for the Kłos server (internal/onscreen). Reads one JSON
// job from standard input and writes one JSON object per line to standard output: {"progress":0.4} while it works, then
// either {"result":{...}} or {"error":{"reason":"...","message":"..."}}. Its log goes to standard error.
//
// There is no CPU mode: without a working Intel GPU it reports gpu_unavailable and stops.

// Anything a native library prints would otherwise corrupt the answers.
var output = new StreamWriter(Console.OpenStandardOutput()) { AutoFlush = true };
Console.SetOut(Console.Error);

using var cancellation = new CancellationTokenSource();
Console.CancelKeyPress += (_, e) =>
{
    e.Cancel = true;
    cancellation.Cancel();
};

try
{
    using var input = Console.OpenStandardInput();
    var job = await JsonSerializer.DeserializeAsync<Job>(input, XRayDocument.JsonOptions, cancellation.Token)
        ?? throw new InvalidJobException("The job is empty.");
    if (string.IsNullOrEmpty(job.Input) || string.IsNullOrEmpty(job.Directory) || string.IsNullOrEmpty(job.Device))
    {
        throw new InvalidJobException("A job needs input, directory and device.");
    }

    if (!File.Exists(job.Device))
    {
        return Fail("gpu_unavailable", $"There is no Intel GPU at {job.Device}.");
    }

    var logger = new ErrorLogger();
    ModelPaths models;
    string provider;
    try
    {
        using var http = new HttpClient { Timeout = Timeout.InfiniteTimeSpan };
        models = await new ModelStore(job.Directory, http, logger).EnsureAsync(cancellation.Token);
        provider = await new OpenVinoStore(job.Directory, http, logger).EnsureAsync(cancellation.Token);
    }
    catch (Exception ex) when (ex is HttpRequestException or IOException or UnauthorizedAccessException or InvalidDataException)
    {
        return Fail("setup", $"The face models or Intel GPU support could not be installed: {ex.Message}");
    }

    using var analyzer = OnnxFaceAnalyzer.TryCreateOnGpu(models, provider, logger, threads: 2);
    if (analyzer is null)
    {
        return Fail("gpu_unavailable", "The Intel GPU could not run the face models. See the log above.");
    }

    var ffmpeg = new FfmpegOptions
    {
        FfmpegPath = job.Ffmpeg ?? "ffmpeg",
        FfprobePath = job.Ffprobe ?? "ffprobe",
        VaapiDevice = job.Device,
        Threads = 2
    };
    var cast = (job.Cast ?? []).Select(c => new CastMember(c.Name, c.Role, c.TmdbId, c.Id, c.Portraits ?? [])).ToList();
    var document = await new XRayPipeline(analyzer, ffmpeg, logger).AnalyzeAsync(
        new AnalysisRequest(job.Input, cast, TimeRange.Merge(job.Skip ?? [])),
        new ProgressLines(Write),
        cancellation.Token);
    Write(new { result = document });
    return 0;
}
catch (Exception ex) when (ex is InvalidJobException or JsonException)
{
    return Fail("invalid_job", ex.Message);
}
catch (InvalidDataException ex)
{
    // ffmpeg could not decode it: a damaged file, or a format this GPU does not decode.
    return Fail("unreadable", ex.Message);
}
catch (OperationCanceledException)
{
    return Fail("cancelled", "Stopped.");
}
catch (Exception ex)
{
    Console.Error.WriteLine(ex);
    return Fail("failed", ex.Message);
}

void Write(object line)
{
    lock (output)
    {
        output.WriteLine(JsonSerializer.Serialize(line, XRayDocument.JsonOptions));
    }
}

int Fail(string reason, string message)
{
    Write(new { error = new { reason, message } });
    return 1;
}

internal sealed record Job(
    string Input,
    string Directory,
    string Device,
    string? Ffmpeg,
    string? Ffprobe,
    IReadOnlyList<JobPerson>? Cast,
    IReadOnlyList<TimeRange>? Skip);

internal sealed record JobPerson(string Name, string? Role, string? TmdbId, string? Id, IReadOnlyList<byte[]>? Portraits);

internal sealed class InvalidJobException(string message) : Exception(message);

/// <summary>Writes a line at most once a second. <see cref="Progress{T}"/> would report late and out of order.</summary>
internal sealed class ProgressLines(Action<object> write) : IProgress<double>
{
    private long _last;

    public void Report(double value)
    {
        var now = Environment.TickCount64;
        if (now - _last < 1000 && value < 1)
        {
            return;
        }

        _last = now;
        write(new { progress = Math.Round(value, 3) });
    }
}

internal sealed class ErrorLogger : ILogger
{
    public IDisposable? BeginScope<TState>(TState state)
        where TState : notnull => null;

    public bool IsEnabled(LogLevel logLevel) => logLevel >= LogLevel.Information;

    public void Log<TState>(LogLevel logLevel, EventId eventId, TState state, Exception? exception, Func<TState, Exception?, string> formatter)
    {
        if (IsEnabled(logLevel))
        {
            Console.Error.WriteLine($"{logLevel}: {formatter(state, exception)}{(exception is null ? "" : " " + exception.Message)}");
        }
    }
}
