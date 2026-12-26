using System.IO.Compression;
using System.Security.Cryptography;
using Microsoft.Extensions.Logging;

namespace XRay.Core.Faces;

public sealed record ModelPaths(string Detector, string Embedder);

/// <summary>
/// Downloads InsightFace's <c>buffalo_l</c> models on first use. Their licence is non-commercial, so they are
/// never bundled.
/// </summary>
public sealed class ModelStore(string directory, HttpClient http, ILogger logger, IProgress<DownloadProgress>? progress = null)
{
    private const string PackageUrl = "https://github.com/deepinsight/insightface/releases/download/v0.7/buffalo_l.zip";
    private const string DetectorFile = "det_10g.onnx";
    private const string EmbedderFile = "w600k_r50.onnx";

    private static readonly Dictionary<string, string> _hashes = new()
    {
        [DetectorFile] = "5838f7fe053675b1c7a08b633df49e7af5495cee0493c7dcf6697200b85b5b91",
        [EmbedderFile] = "4c06341c33c2ca1f86781dab0e829f88ad5b64be9fba56e56bc9ebdefc619e43"
    };

    /// <summary>Returns verified model files, downloading them if they are missing or damaged.</summary>
    public async Task<ModelPaths> EnsureAsync(CancellationToken cancellationToken)
    {
        Directory.CreateDirectory(directory);
        foreach (var (file, hash) in _hashes)
        {
            if (!await MatchesAsync(Path.Combine(directory, file), hash, cancellationToken).ConfigureAwait(false))
            {
                await DownloadAsync(cancellationToken).ConfigureAwait(false);
                break;
            }
        }

        return new ModelPaths(Path.Combine(directory, DetectorFile), Path.Combine(directory, EmbedderFile));
    }

    private static async Task<bool> MatchesAsync(string path, string expected, CancellationToken cancellationToken)
    {
        if (!File.Exists(path))
        {
            return false;
        }

        await using var stream = File.OpenRead(path);
        var hash = await SHA256.HashDataAsync(stream, cancellationToken).ConfigureAwait(false);
        return string.Equals(Convert.ToHexStringLower(hash), expected, StringComparison.Ordinal);
    }

    private async Task DownloadAsync(CancellationToken cancellationToken)
    {
        logger.LogInformation("Downloading face models (about 290 MB) from {Url}", PackageUrl);
        var package = Path.Combine(directory, "buffalo_l.zip.tmp");
        try
        {
            await Download.ToFileAsync(http, PackageUrl, package, "face models", progress, cancellationToken).ConfigureAwait(false);

            using var archive = ZipFile.OpenRead(package);
            foreach (var (file, hash) in _hashes)
            {
                var entry = archive.Entries.FirstOrDefault(e => e.Name == file)
                    ?? throw new InvalidDataException($"{file} is missing from the model package.");
                var temporary = Path.Combine(directory, file + ".tmp");
                entry.ExtractToFile(temporary, overwrite: true);
                if (!await MatchesAsync(temporary, hash, cancellationToken).ConfigureAwait(false))
                {
                    File.Delete(temporary);
                    throw new InvalidDataException($"{file} failed its checksum.");
                }

                File.Move(temporary, Path.Combine(directory, file), overwrite: true);
            }
        }
        finally
        {
            File.Delete(package);
        }
    }
}
