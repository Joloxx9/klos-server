using XRay.Core.Imaging;

namespace XRay.Core.Media;

/// <summary>A frame reduced to how much of each colour it has, and roughly where.</summary>
public sealed record FrameLook(float[] Colours, float[] Tiles)
{
    public const int ColourCount = ColourLevels * ColourLevels * ColourLevels;
    public const int TileCount = TilesAcross * TilesDown * 3;

    private const int GridWidth = 64;
    private const int GridHeight = 36;
    private const int TilesAcross = 8;
    private const int TilesDown = 4;
    private const int ColourLevels = 8;

    // How strongly a different layout counts against two frames with the same colours.
    private const double LayoutWeight = 1.5;

    public static FrameLook Of(RgbFrame frame)
    {
        var colours = new float[ColourCount];
        var tiles = new float[TileCount];
        Span<int> mean = stackalloc int[3];
        for (var y = 0; y < GridHeight; y++)
        {
            for (var x = 0; x < GridWidth; x++)
            {
                Average(frame, x, y, mean);
                const int Step = 256 / ColourLevels;
                colours[(((mean[0] / Step * ColourLevels) + (mean[1] / Step)) * ColourLevels) + (mean[2] / Step)]++;
                var tile = ((y * TilesDown / GridHeight * TilesAcross) + (x * TilesAcross / GridWidth)) * 3;
                for (var channel = 0; channel < 3; channel++)
                {
                    tiles[tile + channel] += mean[channel] / 255f * (TilesAcross * TilesDown) / (GridWidth * GridHeight);
                }
            }
        }

        // Square roots stop one large flat area, such as a wall, from drowning out everything else.
        for (var i = 0; i < colours.Length; i++)
        {
            colours[i] = MathF.Sqrt(colours[i]);
        }

        VectorMath.Normalize(colours);
        return new FrameLook(colours, tiles);
    }

    public double LikenessTo(FrameLook other)
    {
        var squares = 0.0;
        for (var i = 0; i < Tiles.Length; i++)
        {
            var difference = Tiles[i] - other.Tiles[i];
            squares += difference * difference;
        }

        return VectorMath.Dot(Colours, other.Colours) - (LayoutWeight * Math.Sqrt(squares / Tiles.Length));
    }

    private static void Average(RgbFrame frame, int cellX, int cellY, Span<int> mean)
    {
        var left = cellX * frame.Width / GridWidth;
        var right = Math.Max(left + 1, (cellX + 1) * frame.Width / GridWidth);
        var top = cellY * frame.Height / GridHeight;
        var bottom = Math.Max(top + 1, (cellY + 1) * frame.Height / GridHeight);
        mean.Clear();
        for (var y = top; y < bottom; y++)
        {
            for (var x = left; x < right; x++)
            {
                var pixel = ((y * frame.Width) + x) * 3;
                mean[0] += frame.Pixels[pixel];
                mean[1] += frame.Pixels[pixel + 1];
                mean[2] += frame.Pixels[pixel + 2];
            }
        }

        var count = (right - left) * (bottom - top);
        for (var channel = 0; channel < 3; channel++)
        {
            mean[channel] /= count;
        }
    }
}
