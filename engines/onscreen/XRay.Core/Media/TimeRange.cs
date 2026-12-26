namespace XRay.Core.Media;

/// <summary>A half-open span of a title, in seconds.</summary>
public readonly record struct TimeRange(double Start, double End)
{
    public double Duration => End - Start;

    public bool Contains(double time) => time >= Start && time < End;

    /// <summary>Returns what is left of this range outside <paramref name="others"/>, which must be sorted and apart.</summary>
    public IEnumerable<TimeRange> Without(IReadOnlyList<TimeRange> others)
    {
        var start = Start;
        foreach (var other in others)
        {
            if (other.End <= start || other.Start >= End)
            {
                continue;
            }

            if (other.Start > start)
            {
                yield return new TimeRange(start, other.Start);
            }

            start = other.End;
        }

        if (start < End)
        {
            yield return new TimeRange(start, End);
        }
    }

    /// <summary>Sorts ranges and joins those that overlap or sit within <paramref name="maxGap"/> seconds.</summary>
    public static IReadOnlyList<TimeRange> Merge(IEnumerable<TimeRange> ranges, double maxGap = 0)
    {
        var merged = new List<TimeRange>();
        foreach (var range in ranges.Where(r => r.Duration > 0).OrderBy(r => r.Start))
        {
            if (merged.Count > 0 && range.Start - merged[^1].End <= maxGap)
            {
                merged[^1] = merged[^1] with { End = Math.Max(merged[^1].End, range.End) };
            }
            else
            {
                merged.Add(range);
            }
        }

        return merged;
    }
}
