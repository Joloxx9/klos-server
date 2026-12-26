using XRay.Core.Faces;
using XRay.Core.Media;

namespace XRay.Core.Clustering;

/// <summary>One face in one analysed frame.</summary>
public sealed record FaceSighting(SamplePoint Point, DetectedFace Face);

/// <summary>Every sighting believed to show one person.</summary>
public sealed class FaceCluster
{
    // Faces in one frame cover the same time and those in others do not, so any more than a rounding error will do.
    private const double MinOverlap = 0.005;

    public FaceCluster(IReadOnlyList<FaceSighting> sightings)
    {
        Sightings = sightings;
        Embedding = new float[sightings[0].Face.Embedding.Length];
        foreach (var sighting in sightings)
        {
            // Clear faces say more about identity than blurred ones.
            VectorMath.AddScaled(Embedding, sighting.Face.Embedding, sighting.Face.Quality);
        }

        VectorMath.Normalize(Embedding);
        Appearances = TimeRange.Merge(sightings.Select(s => s.Point.Covers), 1e-6);
        ScreenTime = Appearances.Sum(a => a.Duration);
    }

    /// <summary>Restores a cluster from a saved result, which no longer has the sightings.</summary>
    public FaceCluster(float[] embedding, IReadOnlyList<TimeRange> appearances)
    {
        Sightings = [];
        Embedding = embedding;
        Appearances = appearances;
        ScreenTime = Appearances.Sum(a => a.Duration);
    }

    public IReadOnlyList<FaceSighting> Sightings { get; }

    /// <summary>Unit-length average identity.</summary>
    public float[] Embedding { get; }

    /// <summary>When the person is visible, unsmoothed.</summary>
    public IReadOnlyList<TimeRange> Appearances { get; }

    public double ScreenTime { get; }

    /// <summary>True if both were seen in one frame, so they cannot be the same person.</summary>
    public bool SharesFrameWith(FaceCluster other)
    {
        // Both lists are in order, so one walk through them is enough.
        for (int i = 0, j = 0; i < Appearances.Count && j < other.Appearances.Count;)
        {
            var (a, b) = (Appearances[i], other.Appearances[j]);
            if (Math.Min(a.End, b.End) - Math.Max(a.Start, b.Start) > MinOverlap)
            {
                return true;
            }

            if (a.End < b.End)
            {
                i++;
            }
            else
            {
                j++;
            }
        }

        return false;
    }
}
