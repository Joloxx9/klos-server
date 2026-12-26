namespace XRay.Core.Labelling;

/// <summary>A group's average identity vector, one byte per value. That is precise enough to compare and small enough to save.</summary>
public static class FaceSignature
{
    public static byte[] Of(ReadOnlySpan<float> vector)
    {
        var largest = 0f;
        foreach (var value in vector)
        {
            largest = Math.Max(largest, Math.Abs(value));
        }

        var signature = new byte[vector.Length];
        for (var i = 0; i < vector.Length && largest > 0; i++)
        {
            signature[i] = (byte)(sbyte)MathF.Round(vector[i] / largest * sbyte.MaxValue);
        }

        return signature;
    }

    /// <summary>Gives back the vector, at unit length.</summary>
    public static float[] ToVector(byte[] signature)
    {
        var vector = Array.ConvertAll(signature, value => (float)(sbyte)value);
        VectorMath.Normalize(vector);
        return vector;
    }

    /// <summary>Cosine similarity: 1 for the same face. Signatures from different models do not compare, and give 0.</summary>
    public static double Similarity(byte[] left, byte[] right)
    {
        if (left.Length != right.Length)
        {
            return 0;
        }

        long dot = 0, leftSquares = 0, rightSquares = 0;
        for (var i = 0; i < left.Length; i++)
        {
            var (a, b) = ((sbyte)left[i], (sbyte)right[i]);
            dot += a * b;
            leftSquares += a * a;
            rightSquares += b * b;
        }

        return leftSquares == 0 || rightSquares == 0 ? 0 : dot / Math.Sqrt((double)leftSquares * rightSquares);
    }
}
