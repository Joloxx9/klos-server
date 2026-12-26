using System.Numerics;
using System.Runtime.InteropServices;

namespace XRay.Core;

/// <summary>The few vector operations the pipeline needs.</summary>
internal static class VectorMath
{
    public static float Dot(ReadOnlySpan<float> left, ReadOnlySpan<float> right)
    {
        if (left.Length != right.Length)
        {
            throw new ArgumentException("Vectors must have the same length.", nameof(right));
        }

        var leftVectors = MemoryMarshal.Cast<float, Vector<float>>(left);
        var rightVectors = MemoryMarshal.Cast<float, Vector<float>>(right);
        var sum = Vector<float>.Zero;
        for (var i = 0; i < leftVectors.Length; i++)
        {
            sum += leftVectors[i] * rightVectors[i];
        }

        var result = Vector.Sum(sum);
        for (var i = leftVectors.Length * Vector<float>.Count; i < left.Length; i++)
        {
            result += left[i] * right[i];
        }

        return result;
    }

    public static void AddScaled(Span<float> target, ReadOnlySpan<float> source, float scale)
    {
        for (var i = 0; i < target.Length; i++)
        {
            target[i] += source[i] * scale;
        }
    }

    /// <summary>Scales to unit length in place and returns the original length.</summary>
    public static float Normalize(Span<float> vector)
    {
        var length = MathF.Sqrt(Dot(vector, vector));
        if (length > 0)
        {
            for (var i = 0; i < vector.Length; i++)
            {
                vector[i] /= length;
            }
        }

        return length;
    }
}
