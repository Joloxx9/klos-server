using Microsoft.ML.OnnxRuntime;
using XRay.Core.Imaging;

namespace XRay.Core.Faces;

/// <summary>SCRFD face detection (InsightFace <c>det_10g</c>).</summary>
public sealed class ScrfdDetector : IDisposable
{
    private const int AnchorsPerCell = 2;
    private const int BoxValues = 4;
    private const int LandmarkValues = 10;
    private static readonly int[] _strides = [8, 16, 32];

    private readonly InferenceSession _session;
    private readonly string _inputName;

    public ScrfdDetector(string modelPath, SessionOptions options)
    {
        _session = new InferenceSession(modelPath, options);
        _inputName = _session.InputNames[0];
    }

    /// <summary>Length of the image's longest side when fed to the network.</summary>
    public int InputSize { get; init; } = 640;

    public float ScoreThreshold { get; init; } = 0.5f;

    public float OverlapThreshold { get; init; } = 0.4f;

    public IReadOnlyList<FaceCandidate> Detect(RgbFrame frame)
    {
        var scale = (float)InputSize / Math.Max(frame.Width, frame.Height);

        // Pad only up to the next multiple of the largest stride: a wide frame then costs far less than a square.
        var width = RoundUp((int)(frame.Width * scale));
        var height = RoundUp((int)(frame.Height * scale));
        var input = Prepare(frame, scale, width, height);

        using var tensor = OrtValue.CreateTensorValueFromMemory(input, [1, 3, height, width]);
        using var runOptions = new RunOptions();
        using var outputs = _session.Run(runOptions, [_inputName], [tensor], _session.OutputNames);

        var candidates = new List<FaceCandidate>();
        for (var level = 0; level < _strides.Length; level++)
        {
            // Outputs are grouped by kind: three score maps, then three box maps, then three landmark maps.
            Decode(
                outputs[level].GetTensorDataAsSpan<float>(),
                outputs[level + _strides.Length].GetTensorDataAsSpan<float>(),
                outputs[level + (_strides.Length * 2)].GetTensorDataAsSpan<float>(),
                _strides[level],
                width / _strides[level],
                scale,
                candidates);
        }

        return Suppress(candidates, OverlapThreshold);
    }

    public void Dispose() => _session.Dispose();

    /// <summary>Non-maximum suppression: keeps the best-scoring box of each overlapping group.</summary>
    internal static IReadOnlyList<FaceCandidate> Suppress(IEnumerable<FaceCandidate> candidates, float maxOverlap)
    {
        var kept = new List<FaceCandidate>();
        foreach (var candidate in candidates.OrderByDescending(c => c.Score))
        {
            if (kept.TrueForAll(other => other.Box.Overlap(candidate.Box) <= maxOverlap))
            {
                kept.Add(candidate);
            }
        }

        return kept;
    }

    private static int RoundUp(int value) => Math.Max(1, (value + _strides[^1] - 1) / _strides[^1]) * _strides[^1];

    private static float[] Prepare(RgbFrame frame, float scale, int width, int height)
    {
        var plane = width * height;
        var input = new float[plane * 3];
        for (var y = 0; y < height; y++)
        {
            var sourceY = ((y + 0.5f) / scale) - 0.5f;
            for (var x = 0; x < width; x++)
            {
                var sourceX = ((x + 0.5f) / scale) - 0.5f;
                for (var channel = 0; channel < 3; channel++)
                {
                    var value = FaceAligner.Sample(frame, sourceX, sourceY, channel);
                    input[(channel * plane) + (y * width) + x] = (value - 127.5f) / 128f;
                }
            }
        }

        return input;
    }

    private void Decode(
        ReadOnlySpan<float> scores,
        ReadOnlySpan<float> boxes,
        ReadOnlySpan<float> landmarks,
        int stride,
        int columns,
        float scale,
        List<FaceCandidate> results)
    {
        for (var i = 0; i < scores.Length; i++)
        {
            if (scores[i] < ScoreThreshold)
            {
                continue;
            }

            // Predictions are distances from the anchor centre, in strides.
            var cell = i / AnchorsPerCell;
            var centreX = cell % columns * stride;
            var centreY = cell / columns * stride;
            var box = boxes.Slice(i * BoxValues, BoxValues);
            var points = new float[LandmarkValues];
            for (var p = 0; p < LandmarkValues; p += 2)
            {
                points[p] = (centreX + (landmarks[(i * LandmarkValues) + p] * stride)) / scale;
                points[p + 1] = (centreY + (landmarks[(i * LandmarkValues) + p + 1] * stride)) / scale;
            }

            results.Add(new FaceCandidate(
                new FaceBox(
                    (centreX - (box[0] * stride)) / scale,
                    (centreY - (box[1] * stride)) / scale,
                    (centreX + (box[2] * stride)) / scale,
                    (centreY + (box[3] * stride)) / scale),
                scores[i],
                points));
        }
    }
}
