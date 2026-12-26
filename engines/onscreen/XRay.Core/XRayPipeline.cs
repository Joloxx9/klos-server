using System.Diagnostics;
using Microsoft.Extensions.Logging;
using XRay.Core.Clustering;
using XRay.Core.Faces;
using XRay.Core.Imaging;
using XRay.Core.Labelling;
using XRay.Core.Media;
using XRay.Core.Models;

namespace XRay.Core;

/// <summary>A cast member with their portrait images.</summary>
public sealed record CastMember(string Name, string? Role, string? TmdbId, string? SourceId, IReadOnlyList<byte[]> Portraits);

/// <param name="MediaPath">The video file.</param>
/// <param name="Cast">This title's cast in billing order, including an episode's guest stars.</param>
/// <param name="Skip">Ranges to ignore, such as intros and recaps.</param>
public sealed record AnalysisRequest(
    string MediaPath,
    IReadOnlyList<CastMember> Cast,
    IReadOnlyList<TimeRange> Skip);

/// <summary>What was found in one frame.</summary>
internal sealed record WatchedFrame(double Time, FrameLook Look, IReadOnlyList<DetectedFace> Faces);

/// <summary>Works out who is on screen, and when, for one title.</summary>
public sealed class XRayPipeline(IFaceAnalyzer analyzer, FfmpegOptions ffmpeg, ILogger logger)
{
    private const int MaxThumbnails = 4;

    // Pictures of a person are taken at least this many seconds apart, so they differ.
    private const double ThumbnailSpacing = 10;

    // How far either side of a frame its faces are assumed to stay, in seconds.
    private const double MaxReach = 5;

    // Side of the small face pictures in the result, and the fewest pixels a face needs to be worth one.
    private const int PictureSide = 112;
    private const float MinPictureFace = 40;

    // Pictures by face, so the video is read only once.
    private readonly Dictionary<DetectedFace, byte[]> _pictures = new(ReferenceEqualityComparer.Instance);

    /// <summary>Width frames are scaled to. Wider keeps smaller faces but costs memory.</summary>
    public int FrameWidth { get; init; } = 1280;

    /// <summary>Faces whose raw vector is shorter than this are too unclear to identify anyone.</summary>
    public float MinFaceQuality { get; init; } = 10;

    /// <summary>Watches the video, looking at a frame every few seconds.</summary>
    public async Task<XRayDocument> AnalyzeAsync(
        AnalysisRequest request,
        IProgress<double>? progress,
        CancellationToken cancellationToken)
    {
        var started = Stopwatch.GetTimestamp();
        var references = await EmbedCastAsync(request.Cast, cancellationToken).ConfigureAwait(false);
        var video = await VideoInfo.ProbeAsync(ffmpeg, request.MediaPath, cancellationToken).ConfigureAwait(false);
        var (width, height) = video.FitWidth(FrameWidth);
        var frames = await WatchAsync(request, video.Duration, width, height, progress, cancellationToken).ConfigureAwait(false);
        if (frames.Count == 0)
        {
            throw new InvalidDataException("The video has no readable frames.");
        }

        logger.LogInformation("{Frames} frames watched in {Seconds:F1} s", frames.Count, Stopwatch.GetElapsedTime(started).TotalSeconds);
        progress?.Report(1);
        return Conclude(request, video.Duration, frames, references, width, height);
    }

    /// <summary>Gives each frame the stretch of the title nearest to it.</summary>
    internal static IReadOnlyList<TimeRange> Spans(IReadOnlyList<double> times, double duration)
        => times
            .Select((time, i) => new TimeRange(
                i == 0 ? 0 : (times[i - 1] + time) / 2,
                i == times.Count - 1 ? Math.Max(time, duration) : (time + times[i + 1]) / 2))
            .ToList();

    private XRayCluster Describe(int id, FaceCluster cluster, ClusterLabel? label, int width, int height)
    {
        var thumbnails = cluster.Sightings
            .OrderByDescending(s => s.Face.Quality)
            .DistinctBy(s => (int)(s.Point.Time / ThumbnailSpacing))
            .Take(MaxThumbnails)
            .Select(s => new XRayThumbnail(
                Math.Round(s.Point.Time, 3),
                Math.Round(s.Face.Box.Left / width, 4),
                Math.Round(s.Face.Box.Top / height, 4),
                Math.Round(s.Face.Box.Width / width, 4),
                Math.Round(s.Face.Box.Height / height, 4),
                _pictures.GetValueOrDefault(s.Face)))
            .ToList();
        return new XRayCluster(
            id,
            label?.CastIndex,
            Math.Round(label?.Confidence ?? 0, 3),
            Math.Round(label?.Similarity ?? 0, 3),
            thumbnails,
            cluster.Appearances.Select(Rounded).ToList(),
            Signature: FaceSignature.Of(cluster.Embedding));
    }

    private static TimeRange Rounded(TimeRange range) => new(Math.Round(range.Start, 3), Math.Round(range.End, 3));

    /// <summary>Works out who is who, and where scenes change, from what was seen.</summary>
    private XRayDocument Conclude(
        AnalysisRequest request,
        double duration,
        IReadOnlyList<WatchedFrame> frames,
        IReadOnlyList<CastReference> references,
        int width,
        int height)
    {
        var spans = Spans(frames.Select(f => f.Time).ToList(), duration);
        var sightings = frames
            .SelectMany((frame, i) =>
            {
                var covers = new TimeRange(Math.Max(spans[i].Start, frame.Time - MaxReach), Math.Min(spans[i].End, frame.Time + MaxReach));
                return frame.Faces.Select(face => new FaceSighting(new SamplePoint(i, frame.Time, covers), face));
            })
            .ToList();
        var scenes = new SceneDetector().Detect(spans, frames.Select(f => f.Look).ToList());
        var clusters = new FaceClusterer().Cluster(sightings);
        var labels = new CastLabeller().Label(clusters, references);

        logger.LogInformation(
            "{Scenes} scenes, {Faces} faces in {Clusters} clusters, {Named} of them named",
            scenes.Count,
            sightings.Count,
            clusters.Count,
            labels.Count(l => l is not null));
        return new XRayDocument
        {
            GeneratedAt = DateTimeOffset.UtcNow,
            Duration = duration,
            People = PeopleOf(request.Cast),
            Scenes = scenes.Select(Rounded).ToList(),
            Clusters = clusters.Select((cluster, i) => Describe(i, cluster, labels[i], width, height)).ToList()
        };
    }

    private static List<XRayPerson> PeopleOf(IReadOnlyList<CastMember> cast)
        => cast.Select((p, i) => new XRayPerson(i, p.Name, p.Role, p.TmdbId, p.SourceId)).ToList();

    private async Task<List<WatchedFrame>> WatchAsync(
        AnalysisRequest request,
        double duration,
        int width,
        int height,
        IProgress<double>? progress,
        CancellationToken cancellationToken)
    {
        var frames = new List<WatchedFrame>();
        var reader = new FrameReader(ffmpeg);
        var choice = await reader.ChooseAsync(request.MediaPath, duration, cancellationToken).ConfigureAwait(false);
        await foreach (var frame in reader.ReadAsync(request.MediaPath, choice, 0, width, height, cancellationToken).ConfigureAwait(false))
        {
            // Times must rise: the stretches between frames are worked out from them.
            if (frames.Count > 0 && frame.Time <= frames[^1].Time)
            {
                continue;
            }

            frames.Add(await LookAsync(frame, request.Skip, cancellationToken).ConfigureAwait(false));
            progress?.Report(Math.Min(1, frame.Time / duration));
        }

        return frames;
    }

    private async Task<WatchedFrame> LookAsync(RgbFrame frame, IReadOnlyList<TimeRange> skip, CancellationToken cancellationToken)
    {
        var faces = skip.Any(range => range.Contains(frame.Time))
            ? []
            : (await analyzer.AnalyzeAsync(frame, cancellationToken).ConfigureAwait(false)).Where(f => f.Quality >= MinFaceQuality).ToList();
        foreach (var face in faces.Where(f => f.Box.Width >= MinPictureFace))
        {
            _pictures[face] = ImageLoader.CropToJpeg(frame, face.Box.Left, face.Box.Top, face.Box.Right, face.Box.Bottom, PictureSide);
        }

        return new WatchedFrame(frame.Time, FrameLook.Of(frame), faces);
    }

    private async Task<IReadOnlyList<CastReference>> EmbedCastAsync(IReadOnlyList<CastMember> cast, CancellationToken cancellationToken)
    {
        var references = new List<CastReference>();
        for (var i = 0; i < cast.Count; i++)
        {
            var embeddings = await EmbedPortraitsAsync(cast[i].Name, cast[i].Portraits, cancellationToken).ConfigureAwait(false);
            if (embeddings.Count > 0)
            {
                references.Add(new CastReference(i, embeddings));
            }
        }

        return references;
    }

    private async Task<List<float[]>> EmbedPortraitsAsync(string name, IReadOnlyList<byte[]> portraits, CancellationToken cancellationToken)
    {
        var embeddings = new List<float[]>();
        foreach (var portrait in portraits)
        {
            if (ImageLoader.Load(portrait) is not { } image)
            {
                logger.LogWarning("Could not read a portrait of {Name}", name);
                continue;
            }

            var faces = await analyzer.AnalyzeAsync(image, cancellationToken).ConfigureAwait(false);
            if (faces.MaxBy(f => f.Box.Width * f.Box.Height) is { } face)
            {
                embeddings.Add(face.Embedding);
            }
        }

        return embeddings;
    }
}
