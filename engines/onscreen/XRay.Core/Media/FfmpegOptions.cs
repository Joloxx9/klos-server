namespace XRay.Core.Media;

/// <summary>How to run ffmpeg.</summary>
public sealed record FfmpegOptions
{
    /// <summary>Path to ffmpeg 7.0 or newer (Jellyfin 10.11 bundles 7.1).</summary>
    public string FfmpegPath { get; init; } = "ffmpeg";

    public string FfprobePath { get; init; } = "ffprobe";

    /// <summary>
    /// Intel render node such as <c>/dev/dri/renderD128</c> to decode and scale on through VAAPI. Kłos never decodes
    /// on the CPU here.
    /// </summary>
    public required string VaapiDevice { get; init; }

    /// <summary>Decoder threads; 0 lets ffmpeg decide.</summary>
    public int Threads { get; init; }

    /// <summary>
    /// Filter that resizes decoded video and leaves it in normal memory. Scaling happens on the GPU when decoding
    /// does: copying full-size frames back first is slower than not using the GPU at all.
    /// </summary>
    internal string ScaleFilter(int width, int height)
        => $"scale_vaapi=w={width}:h={height}:format=nv12,hwdownload,format=nv12";
}

/// <summary>Names a video for ffmpeg.</summary>
internal static class MediaInput
{
    /// <summary>
    /// A transcode node may read its source over loopback HTTP. Anything else is a path, whose file: prefix stops a
    /// name containing a colon being read as a protocol.
    /// </summary>
    public static string Of(string media)
        => media.StartsWith("http://", StringComparison.Ordinal) || media.StartsWith("https://", StringComparison.Ordinal) ? media : "file:" + media;
}
