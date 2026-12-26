using SkiaSharp;

namespace XRay.Core.Imaging;

/// <summary>Loads still images (cast headshots and thumbnails) into the pipeline's frame format.</summary>
public static class ImageLoader
{
    /// <summary>Decodes an image, shrinking it so its longest side is at most <paramref name="maxSide"/>.</summary>
    /// <returns>The image, or null if it cannot be decoded.</returns>
    public static RgbFrame? Load(byte[] data, int maxSide = 1280)
    {
        using var decoded = SKBitmap.Decode(data);
        if (decoded is null)
        {
            return null;
        }

        var scale = Math.Min(1.0, (double)maxSide / Math.Max(decoded.Width, decoded.Height));
        var info = new SKImageInfo(
            Math.Max(1, (int)(decoded.Width * scale)),
            Math.Max(1, (int)(decoded.Height * scale)),
            SKColorType.Rgba8888,
            SKAlphaType.Unpremul);

        using var bitmap = decoded.Resize(info, new SKSamplingOptions(SKFilterMode.Linear, SKMipmapMode.Linear));
        if (bitmap is null)
        {
            return null;
        }

        return ToFrame(bitmap);
    }

    /// <summary>Cuts a square around a box out of a frame, as a JPEG <paramref name="side"/> pixels wide.</summary>
    internal static byte[] CropToJpeg(RgbFrame source, float left, float top, float right, float bottom, int side)
    {
        // Wider than the face itself, so hair and chin are visible.
        var reach = Math.Max(right - left, bottom - top) * 0.75f;
        var (centreX, centreY) = ((left + right) / 2, (top + bottom) / 2);
        using var target = new SKBitmap(new SKImageInfo(side, side, SKColorType.Rgba8888, SKAlphaType.Opaque));
        var pixels = new byte[side * side * 4];
        for (var y = 0; y < side; y++)
        {
            var fromY = Math.Clamp((int)(centreY - reach + ((y + 0.5f) * 2 * reach / side)), 0, source.Height - 1);
            for (var x = 0; x < side; x++)
            {
                var fromX = Math.Clamp((int)(centreX - reach + ((x + 0.5f) * 2 * reach / side)), 0, source.Width - 1);
                var from = ((fromY * source.Width) + fromX) * 3;
                var to = ((y * side) + x) * 4;
                pixels[to] = source.Pixels[from];
                pixels[to + 1] = source.Pixels[from + 1];
                pixels[to + 2] = source.Pixels[from + 2];
                pixels[to + 3] = byte.MaxValue;
            }
        }

        System.Runtime.InteropServices.Marshal.Copy(pixels, 0, target.GetPixels(), pixels.Length);
        using var image = SKImage.FromBitmap(target);
        using var encoded = image.Encode(SKEncodedImageFormat.Jpeg, 80);
        return encoded.ToArray();
    }

    private static RgbFrame ToFrame(SKBitmap bitmap)
    {
        var rgba = bitmap.GetPixelSpan();
        var rgb = new byte[bitmap.Width * bitmap.Height * 3];
        for (var y = 0; y < bitmap.Height; y++)
        {
            var row = rgba.Slice(y * bitmap.RowBytes, bitmap.Width * 4);
            var target = y * bitmap.Width * 3;
            for (var x = 0; x < bitmap.Width; x++)
            {
                rgb[target++] = row[x * 4];
                rgb[target++] = row[(x * 4) + 1];
                rgb[target++] = row[(x * 4) + 2];
            }
        }

        return new RgbFrame(bitmap.Width, bitmap.Height, rgb);
    }
}
