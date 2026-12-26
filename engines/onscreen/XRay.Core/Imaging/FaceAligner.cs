namespace XRay.Core.Imaging;

/// <summary>Warps a detected face onto the 112x112 five-point template ArcFace was trained on.</summary>
public static class FaceAligner
{
    /// <summary>Side of the aligned crop, in pixels.</summary>
    public const int Size = 112;

    // Left eye, right eye, nose, left mouth corner, right mouth corner.
    private static readonly float[] _template =
    [
        38.2946f, 51.6963f, 73.5318f, 51.5014f, 56.0252f, 71.7366f, 41.5493f, 92.3655f, 70.7299f, 92.2041f
    ];

    /// <summary>
    /// Least-squares similarity transform (rotation, uniform scale, translation; no reflection) from template
    /// space to image space: <c>x' = a*x - b*y + tx</c>, <c>y' = b*x + a*y + ty</c>.
    /// </summary>
    public static (float A, float B, float Tx, float Ty) EstimateTemplateToImage(ReadOnlySpan<float> landmarks)
    {
        const int Points = 5;
        float srcX = 0, srcY = 0, dstX = 0, dstY = 0;
        for (var i = 0; i < Points; i++)
        {
            srcX += _template[i * 2] / Points;
            srcY += _template[(i * 2) + 1] / Points;
            dstX += landmarks[i * 2] / Points;
            dstY += landmarks[(i * 2) + 1] / Points;
        }

        float dot = 0, cross = 0, norm = 0;
        for (var i = 0; i < Points; i++)
        {
            var sx = _template[i * 2] - srcX;
            var sy = _template[(i * 2) + 1] - srcY;
            var dx = landmarks[i * 2] - dstX;
            var dy = landmarks[(i * 2) + 1] - dstY;
            dot += (sx * dx) + (sy * dy);
            cross += (sx * dy) - (sy * dx);
            norm += (sx * sx) + (sy * sy);
        }

        var a = dot / norm;
        var b = cross / norm;
        return (a, b, dstX - (a * srcX) + (b * srcY), dstY - (b * srcX) - (a * srcY));
    }

    /// <summary>Writes the aligned crop as planar RGB, normalised to [-1, 1], into <paramref name="destination"/>.</summary>
    public static void WriteAligned(RgbFrame frame, ReadOnlySpan<float> landmarks, Span<float> destination)
    {
        var (a, b, tx, ty) = EstimateTemplateToImage(landmarks);
        const int Plane = Size * Size;
        for (var y = 0; y < Size; y++)
        {
            for (var x = 0; x < Size; x++)
            {
                var sx = (a * x) - (b * y) + tx;
                var sy = (b * x) + (a * y) + ty;
                var offset = (y * Size) + x;
                for (var channel = 0; channel < 3; channel++)
                {
                    destination[(channel * Plane) + offset] = (Sample(frame, sx, sy, channel) - 127.5f) / 127.5f;
                }
            }
        }
    }

    /// <summary>Bilinear sample; anything outside the frame is black.</summary>
    internal static float Sample(RgbFrame frame, float x, float y, int channel)
    {
        var x0 = (int)MathF.Floor(x);
        var y0 = (int)MathF.Floor(y);
        var fx = x - x0;
        var fy = y - y0;
        var top = (Pixel(frame, x0, y0, channel) * (1 - fx)) + (Pixel(frame, x0 + 1, y0, channel) * fx);
        var bottom = (Pixel(frame, x0, y0 + 1, channel) * (1 - fx)) + (Pixel(frame, x0 + 1, y0 + 1, channel) * fx);
        return (top * (1 - fy)) + (bottom * fy);
    }

    private static float Pixel(RgbFrame frame, int x, int y, int channel)
        => (uint)x < (uint)frame.Width && (uint)y < (uint)frame.Height
            ? frame.Pixels[(((y * frame.Width) + x) * 3) + channel]
            : 0;
}
