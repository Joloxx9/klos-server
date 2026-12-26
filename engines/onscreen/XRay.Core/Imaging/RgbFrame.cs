namespace XRay.Core.Imaging;

/// <summary>A packed 8-bit RGB image. <paramref name="Time"/> is seconds from the start of the title.</summary>
public sealed record RgbFrame(int Width, int Height, byte[] Pixels, double Time = 0);
