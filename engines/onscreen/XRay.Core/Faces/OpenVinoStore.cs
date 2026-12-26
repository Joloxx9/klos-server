using System.IO.Compression;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using Microsoft.Extensions.Logging;

namespace XRay.Core.Faces;

/// <summary>
/// Downloads Intel's OpenVINO provider for ONNX Runtime on first use. It is far larger than everything else put
/// together and only helps on machines with an Intel GPU.
/// </summary>
public sealed class OpenVinoStore(string directory, HttpClient http, ILogger logger, IProgress<DownloadProgress>? progress = null)
{
    private const string Version = "1.9.0";
    private const string PackageUrl = $"https://api.nuget.org/v3-flatcontainer/intel.ml.onnxruntime.ep.openvino/{Version}/intel.ml.onnxruntime.ep.openvino.{Version}.nupkg";
    private const string PackageHash = "e7ec0477afdece2407141bc6f1e8d7153aea864283c94614ea39b2c4f0e74880";
    private const string NativeFolder = "runtimes/linux-x64/native/";
    private const string Library = "libonnxruntime_providers_openvino_plugin.so";

    /// <summary>Whether a build exists for this machine.</summary>
    public static bool IsSupported => OperatingSystem.IsLinux() && RuntimeInformation.ProcessArchitecture == Architecture.X64;

    /// <summary>Returns the path of the provider library, downloading it if needed.</summary>
    public async Task<string> EnsureAsync(CancellationToken cancellationToken)
    {
        var installed = Path.Combine(directory, "openvino-" + Version);
        if (Directory.Exists(installed))
        {
            return Path.Combine(installed, Library);
        }

        Directory.CreateDirectory(directory);
        logger.LogInformation("Downloading Intel GPU support (about 130 MB) from {Url}", PackageUrl);
        var package = Path.Combine(directory, "openvino.nupkg.tmp");
        var unpacked = installed + ".tmp";
        try
        {
            await Download.ToFileAsync(http, PackageUrl, package, "Intel GPU support", progress, cancellationToken).ConfigureAwait(false);

            await using (var stream = File.OpenRead(package))
            {
                var hash = Convert.ToHexStringLower(await SHA256.HashDataAsync(stream, cancellationToken).ConfigureAwait(false));
                if (hash != PackageHash)
                {
                    throw new InvalidDataException("The OpenVINO package failed its checksum.");
                }
            }

            if (Directory.Exists(unpacked))
            {
                Directory.Delete(unpacked, recursive: true);
            }

            Directory.CreateDirectory(unpacked);
            using (var archive = ZipFile.OpenRead(package))
            {
                foreach (var entry in archive.Entries.Where(e => e.FullName.StartsWith(NativeFolder, StringComparison.Ordinal) && e.Name.Length > 0))
                {
                    entry.ExtractToFile(Path.Combine(unpacked, entry.Name));
                }
            }

            // Renamed only once complete, so an interrupted download is never mistaken for a finished one.
            Directory.Move(unpacked, installed);
        }
        finally
        {
            File.Delete(package);
        }

        return Path.Combine(installed, Library);
    }
}
