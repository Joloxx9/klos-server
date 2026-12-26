using System.Text.Json;
using System.Text.Json.Serialization;
using XRay.Core.Media;

namespace XRay.Core.Models;

/// <summary>The saved result for one media file.</summary>
public sealed record XRayDocument
{
    /// <summary>Raised whenever older files can no longer be read.</summary>
    public const int CurrentVersion = 1;

    public static JsonSerializerOptions JsonOptions { get; } = new(JsonSerializerDefaults.Web)
    {
        DefaultIgnoreCondition = JsonIgnoreCondition.WhenWritingNull,
        Encoder = System.Text.Encodings.Web.JavaScriptEncoder.UnsafeRelaxedJsonEscaping
    };

    public int Version { get; init; } = CurrentVersion;

    public required DateTimeOffset GeneratedAt { get; init; }

    public required double Duration { get; init; }

    /// <summary>The cast that clusters were matched against, in billing order.</summary>
    public required IReadOnlyList<XRayPerson> People { get; init; }

    /// <summary>Contiguous scenes covering the whole title.</summary>
    public required IReadOnlyList<TimeRange> Scenes { get; init; }

    /// <summary>Everyone found, named or not. Corrections work on these.</summary>
    public required IReadOnlyList<XRayCluster> Clusters { get; init; }
}

/// <param name="Id">Key used within the document.</param>
/// <param name="TmdbId">TMDB person ID, when known.</param>
/// <param name="SourceId">The server's own person ID.</param>
public sealed record XRayPerson(int Id, string Name, string? Role, string? TmdbId, string? SourceId);

/// <param name="Id">Stable within the document.</param>
/// <param name="PersonId">The matching <see cref="XRayPerson.Id"/>, or null if unidentified.</param>
/// <param name="Similarity">Cosine similarity to the best portrait, or to the named cluster it resembles.</param>
/// <param name="Thumbnails">Where to crop pictures of this person: clearest first, each from a different moment.</param>
/// <param name="Appearances">When they are on screen.</param>
/// <param name="Signature">What they look like, to find them again in another file.</param>
public sealed record XRayCluster(
    int Id,
    int? PersonId,
    double Confidence,
    double Similarity,
    IReadOnlyList<XRayThumbnail> Thumbnails,
    IReadOnlyList<TimeRange> Appearances,
    byte[] Signature);

/// <summary>A face position; coordinates are fractions of the frame, so they hold at any resolution.</summary>
/// <param name="Picture">The face as a small JPEG, for whoever corrects names.</param>
public sealed record XRayThumbnail(double Time, double Left, double Top, double Width, double Height, byte[]? Picture);
