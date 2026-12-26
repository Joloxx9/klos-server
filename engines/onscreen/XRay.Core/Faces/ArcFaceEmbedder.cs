using Microsoft.ML.OnnxRuntime;
using XRay.Core.Imaging;

namespace XRay.Core.Faces;

/// <summary>ArcFace identity vectors (InsightFace <c>w600k_r50</c>).</summary>
public sealed class ArcFaceEmbedder : IDisposable
{
    /// <summary>Length of an identity vector.</summary>
    public const int VectorLength = 512;

    private const int CropValues = 3 * FaceAligner.Size * FaceAligner.Size;
    private const int MaxBatch = 8;

    private readonly InferenceSession _session;
    private readonly string _inputName;

    public ArcFaceEmbedder(string modelPath, SessionOptions options)
    {
        _session = new InferenceSession(modelPath, options);
        _inputName = _session.InputNames[0];
    }

    public IReadOnlyList<DetectedFace> Embed(RgbFrame frame, IReadOnlyList<FaceCandidate> faces)
    {
        var results = new List<DetectedFace>(faces.Count);
        foreach (var batch in faces.Chunk(MaxBatch))
        {
            var input = new float[batch.Length * CropValues];
            for (var i = 0; i < batch.Length; i++)
            {
                FaceAligner.WriteAligned(frame, batch[i].Landmarks, input.AsSpan(i * CropValues, CropValues));
            }

            using var tensor = OrtValue.CreateTensorValueFromMemory(input, [batch.Length, 3, FaceAligner.Size, FaceAligner.Size]);
            using var runOptions = new RunOptions();
            using var outputs = _session.Run(runOptions, [_inputName], [tensor], _session.OutputNames);
            var vectors = outputs[0].GetTensorDataAsSpan<float>();
            var length = vectors.Length / batch.Length;
            for (var i = 0; i < batch.Length; i++)
            {
                var embedding = vectors.Slice(i * length, length).ToArray();
                var quality = VectorMath.Normalize(embedding);
                results.Add(new DetectedFace(batch[i].Box, batch[i].Score, embedding, quality));
            }
        }

        return results;
    }

    public void Dispose() => _session.Dispose();
}
