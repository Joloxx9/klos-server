using XRay.Core.Clustering;

namespace XRay.Core.Labelling;

/// <summary>A cast member and the identity vectors of their reference portraits, in billing order.</summary>
public sealed record CastReference(int CastIndex, IReadOnlyList<float[]> Embeddings);

/// <summary>Who a cluster is. <paramref name="Confidence"/> runs from 0 to 1.</summary>
public readonly record struct ClusterLabel(int CastIndex, double Similarity, double Confidence);

/// <summary>Names clusters using only this title's cast.</summary>
public sealed class CastLabeller
{
    /// <summary>Similarity to a portrait below which a cluster stays unnamed.</summary>
    public double MinSimilarity { get; init; } = 0.25;

    /// <summary>Similarity needed to add a further cluster to someone who already has one.</summary>
    public double MinExtraSimilarity { get; init; } = 0.32;

    /// <summary>Similarity needed to join an already named cluster, when no portrait matches.</summary>
    public double MinAdoptionSimilarity { get; init; } = 0.25;

    /// <summary>How much closer that named cluster must be than anyone else in the film.</summary>
    public double MinAdoptionMargin { get; init; } = 0.1;

    /// <summary>A cluster may lose its best match to another cluster only for someone this close behind.</summary>
    public double MaxCompromise { get; init; } = 0.08;

    /// <summary>How far billing order may tip a close call. It never creates a match by itself.</summary>
    public double BillingWeight { get; init; } = 0.05;

    /// <returns>A label per cluster, or null where nobody in the cast fits.</returns>
    public IReadOnlyList<ClusterLabel?> Label(IReadOnlyList<FaceCluster> clusters, IReadOnlyList<CastReference> cast)
    {
        var labels = new ClusterLabel?[clusters.Count];
        if (clusters.Count == 0 || cast.Count == 0)
        {
            return labels;
        }

        var similarity = new double[clusters.Count, cast.Count];
        var scores = new double[clusters.Count, cast.Count];
        var longest = clusters.Max(c => c.ScreenTime);
        for (var c = 0; c < clusters.Count; c++)
        {
            for (var p = 0; p < cast.Count; p++)
            {
                similarity[c, p] = cast[p].Embeddings.Max(e => (double)VectorMath.Dot(clusters[c].Embedding, e));
            }

            var best = Enumerable.Range(0, cast.Count).Max(p => similarity[c, p]);
            for (var p = 0; p < cast.Count; p++)
            {
                if (similarity[c, p] >= MinSimilarity && similarity[c, p] >= best - MaxCompromise)
                {
                    // People with a lot of screen time tend to be billed high.
                    var prior = BillingWeight * (clusters[c].ScreenTime / longest) / (1 + (cast[p].CastIndex / 5.0));
                    scores[c, p] = similarity[c, p] + prior;
                }
            }
        }

        var assignment = HungarianAssignment.Maximize(scores);
        for (var c = 0; c < clusters.Count; c++)
        {
            if (assignment[c] >= 0)
            {
                labels[c] = CreateLabel(c, assignment[c]);
            }
        }

        // One person often splits into several clusters (a disguise, a flashback), so the leftovers may join
        // someone already named, as long as the two are never on screen together.
        foreach (var c in Enumerable.Range(0, clusters.Count).Where(c => labels[c] is null))
        {
            var p = Enumerable.Range(0, cast.Count).MaxBy(p => similarity[c, p]);
            var sharesFrame = Enumerable.Range(0, clusters.Count)
                .Any(other => labels[other]?.CastIndex == cast[p].CastIndex && clusters[other].SharesFrameWith(clusters[c]));
            if (similarity[c, p] >= MinExtraSimilarity && !sharesFrame)
            {
                labels[c] = CreateLabel(c, p);
            }
        }

        AdoptByFilmLikeness(clusters, labels);
        return labels;

        ClusterLabel CreateLabel(int c, int p)
        {
            var runnerUp = Enumerable.Range(0, cast.Count).Where(o => o != p).Select(o => similarity[c, o]).DefaultIfEmpty(0).Max();
            return new ClusterLabel(cast[p].CastIndex, similarity[c, p], Confidence(similarity[c, p], similarity[c, p] - runnerUp));
        }
    }

    /// <summary>
    /// Names clusters that match no portrait but resemble someone already named. Side profiles rarely match a
    /// front-facing headshot, yet do match the same person's other angles in the same film.
    /// </summary>
    private void AdoptByFilmLikeness(IReadOnlyList<FaceCluster> clusters, ClusterLabel?[] labels)
    {
        // Compare only with clusters named from portraits, so one mistake cannot spread.
        var named = (ClusterLabel?[])labels.Clone();
        for (var c = 0; c < clusters.Count; c++)
        {
            if (named[c] is not null)
            {
                continue;
            }

            var others = Enumerable.Range(0, clusters.Count)
                .Where(o => o != c)
                .Select(o => (Index: o, Similarity: (double)VectorMath.Dot(clusters[c].Embedding, clusters[o].Embedding)))
                .ToList();
            var candidates = others.Where(o => named[o.Index] is not null).ToList();
            if (candidates.Count == 0)
            {
                continue;
            }

            var best = candidates.MaxBy(o => o.Similarity);
            var person = named[best.Index]!.Value.CastIndex;

            // Rivals include larger unnamed clusters: their fragments must not go to a cast member. Smaller ones
            // are ignored, being likely fragments of this same person.
            var rival = others
                .Where(o => named[o.Index] is { } label
                    ? label.CastIndex != person
                    : clusters[o.Index].ScreenTime > clusters[c].ScreenTime)
                .Select(o => o.Similarity)
                .DefaultIfEmpty(0)
                .Max();
            var margin = best.Similarity - Math.Max(0, rival);
            var sharesFrame = candidates.Any(o => named[o.Index]!.Value.CastIndex == person && clusters[o.Index].SharesFrameWith(clusters[c]));
            if (best.Similarity >= MinAdoptionSimilarity && margin >= MinAdoptionMargin && !sharesFrame)
            {
                // No surer than the name it is borrowing.
                var confidence = Math.Min(Confidence(best.Similarity, margin), named[best.Index]!.Value.Confidence);
                labels[c] = new ClusterLabel(person, best.Similarity, confidence);
            }
        }
    }

    /// <summary>High only when the match is both strong and clearly ahead of the next person.</summary>
    internal static double Confidence(double similarity, double margin)
        => Math.Clamp((similarity - 0.15) / 0.35, 0, 1) * Math.Clamp(0.5 + (margin * 2.5), 0, 1);
}
