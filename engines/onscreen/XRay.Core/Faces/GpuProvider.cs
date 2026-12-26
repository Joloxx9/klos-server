using Microsoft.ML.OnnxRuntime;

namespace XRay.Core.Faces;

/// <summary>
/// Loads an ONNX Runtime execution provider plugin, such as Intel's OpenVINO, into this process. The host decides
/// which library to supply, so the core carries no GPU dependency itself.
/// </summary>
internal static class GpuProvider
{
    private static readonly Lock _lock = new();
    private static readonly HashSet<string> _registered = [];

    /// <summary>Returns the first GPU the library can use, or null if there is none.</summary>
    public static OrtEpDevice? FindDevice(string libraryPath)
    {
        // Registration is process-wide, and repeating it is an error.
        lock (_lock)
        {
            if (!_registered.Contains(libraryPath))
            {
                OrtEnv.Instance().RegisterExecutionProviderLibrary(Path.GetFileNameWithoutExtension(libraryPath), libraryPath);
                _registered.Add(libraryPath);
            }
        }

        // OpenVINO also lists an ".AUTO" variant that may quietly choose the CPU.
        return OrtEnv.Instance().GetEpDevices().FirstOrDefault(
            device => device.HardwareDevice.Type == OrtHardwareDeviceType.GPU
                && !device.EpName.EndsWith(".AUTO", StringComparison.Ordinal)
                && device.EpMetadata.Entries.TryGetValue("library_path", out var path)
                && path == libraryPath);
    }
}
