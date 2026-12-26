using System.Runtime.InteropServices;
using Microsoft.ML.OnnxRuntime;
using Microsoft.Extensions.Logging;
using XRay.Core.Imaging;

namespace XRay.Core.Faces;

/// <summary>Runs detection and embedding on an Intel GPU. Kłos has no CPU mode.</summary>
public sealed class OnnxFaceAnalyzer : IFaceAnalyzer
{
    private readonly SessionOptions _options;
    private readonly ScrfdDetector _detector;
    private readonly ArcFaceEmbedder _embedder;

    static OnnxFaceAnalyzer()
    {
        // ONNX Runtime reports usage to Microsoft unless told not to before it loads. .NET's own method for setting
        // variables is not seen by native libraries.
        if (OperatingSystem.IsLinux())
        {
            _ = SetVariable("ORT_DISABLE_TELEMETRY", "1", 1);
        }

        OrtEnv.Instance().DisableTelemetryEvents();
    }

    private OnnxFaceAnalyzer(ModelPaths models, int threads, OrtEpDevice gpu)
    {
        _options = new SessionOptions
        {
            IntraOpNumThreads = threads > 0 ? threads : Math.Max(1, Environment.ProcessorCount / 2),

            // The detector declares square outputs, so every widescreen frame would log harmless warnings.
            LogSeverityLevel = OrtLoggingLevel.ORT_LOGGING_LEVEL_ERROR
        };

        // Idle worker threads spin by default, which would burn CPU that playback needs.
        _options.AddSessionConfigEntry("session.intra_op.allow_spinning", "0");
        _options.AppendExecutionProvider(OrtEnv.Instance(), [gpu], new Dictionary<string, string>());
        _detector = new ScrfdDetector(models.Detector, _options);
        _embedder = new ArcFaceEmbedder(models.Embedder, _options);
    }

    /// <summary>Faces narrower than this many pixels are too small to recognise and are dropped.</summary>
    public float MinFaceWidth { get; init; } = 28;

    /// <summary>
    /// Uses a GPU if the given execution provider library finds a working one, otherwise returns null.
    /// </summary>
    public static OnnxFaceAnalyzer? TryCreateOnGpu(ModelPaths models, string providerLibrary, ILogger logger, int threads = 0)
    {
        OnnxFaceAnalyzer? analyzer = null;
        try
        {
            if (GpuProvider.FindDevice(providerLibrary) is { } device)
            {
                analyzer = new OnnxFaceAnalyzer(models, threads, device);
                analyzer.WarmUp();
                logger.LogInformation("Recognising faces on the GPU with {Provider}", device.EpName);
                return analyzer;
            }

            logger.LogWarning("No usable GPU found");
        }
        catch (Exception ex) when (ex is OnnxRuntimeException or DllNotFoundException)
        {
            analyzer?.Dispose();
            logger.LogWarning(ex, "The GPU could not run the face models");
        }

        return null;
    }

    public Task<IReadOnlyList<DetectedFace>> AnalyzeAsync(RgbFrame frame, CancellationToken cancellationToken)
        => Task.Run(
            () =>
            {
                var faces = _detector.Detect(frame).Where(face => face.Box.Width >= MinFaceWidth).ToList();
                cancellationToken.ThrowIfCancellationRequested();
                return _embedder.Embed(frame, faces);
            },
            cancellationToken);

    [DllImport("libc", EntryPoint = "setenv")]
    private static extern int SetVariable([MarshalAs(UnmanagedType.LPUTF8Str)] string name, [MarshalAs(UnmanagedType.LPUTF8Str)] string value, int overwrite);

    /// <summary>Runs both models once, so a driver that loads but cannot compute is caught before a title starts.</summary>
    private void WarmUp()
    {
        var frame = new RgbFrame(FaceAligner.Size, FaceAligner.Size, new byte[FaceAligner.Size * FaceAligner.Size * 3], 0);
        _detector.Detect(frame);
        _embedder.Embed(frame, [new FaceCandidate(default, 0, [38, 52, 74, 52, 56, 72, 42, 92, 71, 92])]);
    }

    public void Dispose()
    {
        _embedder.Dispose();
        _detector.Dispose();
        _options.Dispose();
    }
}
