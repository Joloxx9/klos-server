namespace XRay.Core.Faces;

/// <summary>A box in frame pixels.</summary>
public readonly record struct FaceBox(float Left, float Top, float Right, float Bottom)
{
    public float Width => Right - Left;

    public float Height => Bottom - Top;

    /// <summary>Intersection over union: 1 for identical boxes, 0 for disjoint ones.</summary>
    public float Overlap(FaceBox other)
    {
        var width = MathF.Min(Right, other.Right) - MathF.Max(Left, other.Left);
        var height = MathF.Min(Bottom, other.Bottom) - MathF.Max(Top, other.Top);
        if (width <= 0 || height <= 0)
        {
            return 0;
        }

        var intersection = width * height;
        return intersection / ((Width * Height) + (other.Width * other.Height) - intersection);
    }
}

/// <summary>A detector hit. Landmarks are five x,y pairs: eyes, nose, mouth corners.</summary>
public sealed record FaceCandidate(FaceBox Box, float Score, float[] Landmarks);

/// <summary>A face with its identity vector.</summary>
/// <param name="Box">Position in frame pixels.</param>
/// <param name="Score">Detector confidence, 0-1.</param>
/// <param name="Embedding">Unit-length ArcFace vector.</param>
/// <param name="Quality">Length of the raw ArcFace vector, which falls for blurred, tiny or turned-away faces.</param>
public sealed record DetectedFace(FaceBox Box, float Score, float[] Embedding, float Quality);

/// <summary>Finds and embeds every usable face in a frame.</summary>
public interface IFaceAnalyzer : IDisposable
{
    Task<IReadOnlyList<DetectedFace>> AnalyzeAsync(Imaging.RgbFrame frame, CancellationToken cancellationToken);
}
