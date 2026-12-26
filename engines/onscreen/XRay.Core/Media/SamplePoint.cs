namespace XRay.Core.Media;

/// <summary>One analysed frame.</summary>
/// <param name="Index">Its place among the analysed frames.</param>
/// <param name="Time">Seconds into the title.</param>
/// <param name="Covers">The stretch of the title it stands for.</param>
public readonly record struct SamplePoint(int Index, double Time, TimeRange Covers);
