namespace XRay.Core.Faces;

/// <param name="Name">What is being downloaded, in words an admin would recognise.</param>
/// <param name="Received">Bytes so far.</param>
/// <param name="Size">Total bytes, when the server says.</param>
public sealed record DownloadProgress(string Name, long Received, long? Size);

internal static class Download
{
    private const int BufferSize = 1 << 20;

    public static async Task ToFileAsync(
        HttpClient http,
        string url,
        string path,
        string name,
        IProgress<DownloadProgress>? progress,
        CancellationToken cancellationToken)
    {
        using var response = await http.GetAsync(url, HttpCompletionOption.ResponseHeadersRead, cancellationToken).ConfigureAwait(false);
        response.EnsureSuccessStatusCode();
        var size = response.Content.Headers.ContentLength;
        await using var source = await response.Content.ReadAsStreamAsync(cancellationToken).ConfigureAwait(false);
        await using var target = File.Create(path);
        var buffer = new byte[BufferSize];
        long received = 0;
        progress?.Report(new DownloadProgress(name, received, size));
        int read;
        while ((read = await source.ReadAsync(buffer, cancellationToken).ConfigureAwait(false)) > 0)
        {
            await target.WriteAsync(buffer.AsMemory(0, read), cancellationToken).ConfigureAwait(false);
            received += read;
            progress?.Report(new DownloadProgress(name, received, size));
        }
    }
}
