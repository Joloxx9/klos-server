namespace XRay.Core.Media;

/// <summary>
/// Groups views, each a frame and the stretch it stands for, into scenes by how they look. A conversation cuts
/// back and forth between the same few views, so a cut with closely matching views on both sides is inside a
/// scene, and one without is a scene change.
/// </summary>
public sealed class SceneDetector
{
    /// <summary>Views further apart than this many seconds are not compared.</summary>
    public double MaxLinkGap { get; init; } = 30;

    /// <summary>Likeness across a cut below which a new scene starts. 1 is identical.</summary>
    public double MinLikeness { get; init; } = 0.69;

    /// <summary>Shorter scenes are joined to whichever neighbour looks more alike.</summary>
    public double MinDuration { get; init; } = 20;

    /// <summary>Longer scenes are split at their weakest cut. Dark places look alike and would otherwise run together.</summary>
    public double MaxDuration { get; init; } = 300;

    /// <summary>Returns contiguous scenes covering the whole title, each made of whole views.</summary>
    public IReadOnlyList<TimeRange> Detect(IReadOnlyList<TimeRange> views, IReadOnlyList<FrameLook> looks)
    {
        if (views.Count == 0)
        {
            return [];
        }

        var likeness = LikenessAcrossCuts(views, looks);

        // Indexes of the views that open a scene, plus the end of the title.
        var starts = Enumerable.Range(0, views.Count).Where(i => i == 0 || likeness[i] < MinLikeness).Append(views.Count).ToList();
        JoinShortScenes(views, likeness, starts);
        SplitLongScenes(views, likeness, starts);
        return starts.Zip(starts.Skip(1), (first, next) => Span(views, first, next)).ToList();
    }

    private static TimeRange Span(IReadOnlyList<TimeRange> views, int first, int next) => new(views[first].Start, views[next - 1].End);

    /// <summary>For the cut before each view, the best match between any nearby pair of views either side of it.</summary>
    private double[] LikenessAcrossCuts(IReadOnlyList<TimeRange> views, IReadOnlyList<FrameLook> looks)
    {
        var likeness = new double[views.Count];
        for (var i = 0; i < views.Count; i++)
        {
            for (var j = i + 1; j < views.Count && views[j].Start - views[i].End <= MaxLinkGap; j++)
            {
                var best = looks[i].LikenessTo(looks[j]);
                for (var cut = i + 1; cut <= j; cut++)
                {
                    likeness[cut] = Math.Max(likeness[cut], best);
                }
            }
        }

        return likeness;
    }

    private void JoinShortScenes(IReadOnlyList<TimeRange> views, double[] likeness, List<int> starts)
    {
        while (starts.Count > 2)
        {
            var shortest = Enumerable.Range(0, starts.Count - 1).MinBy(s => Span(views, starts[s], starts[s + 1]).Duration);
            if (Span(views, starts[shortest], starts[shortest + 1]).Duration >= MinDuration)
            {
                return;
            }

            var before = shortest > 0 ? likeness[starts[shortest]] : double.NegativeInfinity;
            var after = shortest + 2 < starts.Count ? likeness[starts[shortest + 1]] : double.NegativeInfinity;
            starts.RemoveAt(before >= after ? shortest : shortest + 1);
        }
    }

    private void SplitLongScenes(IReadOnlyList<TimeRange> views, double[] likeness, List<int> starts)
    {
        for (var s = 0; s < starts.Count - 1;)
        {
            var (first, next) = (starts[s], starts[s + 1]);
            var cuts = Enumerable.Range(first + 1, next - first - 1)
                .Where(cut => Span(views, first, cut).Duration >= MinDuration && Span(views, cut, next).Duration >= MinDuration)
                .ToList();
            if (Span(views, first, next).Duration > MaxDuration && cuts.Count > 0)
            {
                starts.Insert(s + 1, cuts.MinBy(cut => likeness[cut]));
            }
            else
            {
                s++;
            }
        }
    }
}
