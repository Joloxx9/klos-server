namespace XRay.Core.Clustering;

/// <summary>
/// Average-linkage agglomerative clustering with cannot-link constraints, using the nearest-neighbour-chain
/// algorithm: the same result as repeatedly merging the closest pair, in O(n^2) time and O(n) memory.
/// </summary>
/// <remarks>
/// For unit vectors, the mean similarity between two clusters is the dot product of their weighted sums divided
/// by their weights, so no pairwise matrix is needed. A chain is valid because merging two clusters never
/// brings the result closer to a third than the nearer of the pair was; forbidding conflicting merges keeps
/// that property.
/// </remarks>
public sealed class FaceClusterer
{
    /// <summary>Mean similarity below which clusters stay apart.</summary>
    public float MinSimilarity { get; init; } = 0.35f;

    public IReadOnlyList<FaceCluster> Cluster(IReadOnlyList<FaceSighting> sightings)
    {
        var active = sightings.Select(sighting => new Node(sighting)).ToList();
        LinkConflicts(active);

        var results = new List<FaceCluster>();
        var chain = new List<Node>();
        while (active.Count > 0)
        {
            if (chain.Count == 0)
            {
                chain.Add(active[^1]);
            }

            var current = chain[^1];
            var previous = chain.Count > 1 ? chain[^2] : null;
            var (nearest, similarity) = FindNearest(current, previous, active);

            if (nearest is null || similarity < MinSimilarity)
            {
                // Nothing will ever come closer, so this cluster is finished.
                results.Add(new FaceCluster(current.Sightings));
                active.Remove(current);
                current.Detach();
                chain.RemoveAt(chain.Count - 1);
            }
            else if (nearest == previous)
            {
                chain.RemoveRange(chain.Count - 2, 2);
                active.Remove(current);
                active.Remove(nearest);
                active.Add(Node.Merge(current, nearest));
            }
            else
            {
                chain.Add(nearest);
            }
        }

        return results.OrderByDescending(c => c.ScreenTime).ThenBy(c => c.Appearances[0].Start).ToList();
    }

    private static (Node? Nearest, float Similarity) FindNearest(Node current, Node? previous, List<Node> active)
    {
        // Starting from the previous link makes ties resolve to it, which is what ends a chain.
        var nearest = previous;
        var best = previous is null ? float.NegativeInfinity : current.SimilarityTo(previous);
        foreach (var candidate in active)
        {
            if (candidate == current || candidate == previous || current.Conflicts.Contains(candidate))
            {
                continue;
            }

            var similarity = current.SimilarityTo(candidate);
            if (similarity > best)
            {
                (nearest, best) = (candidate, similarity);
            }
        }

        return (nearest, best);
    }

    /// <summary>Two faces in the same frame are different people.</summary>
    private static void LinkConflicts(List<Node> nodes)
    {
        var byFrame = nodes.GroupBy(node => node.Sightings[0].Point.Index);
        foreach (var frame in byFrame)
        {
            var together = frame.ToList();
            foreach (var node in together)
            {
                node.Conflicts.UnionWith(together.Where(other => other != node));
            }
        }
    }

    private sealed class Node
    {
        private readonly float[] _sum;
        private readonly float _weight;

        public Node(FaceSighting sighting)
        {
            Sightings = [sighting];

            // Clear faces say more about identity than blurred ones.
            _weight = sighting.Face.Quality;
            _sum = new float[sighting.Face.Embedding.Length];
            VectorMath.AddScaled(_sum, sighting.Face.Embedding, _weight);
        }

        private Node(List<FaceSighting> sightings, float[] sum, float weight)
        {
            Sightings = sightings;
            _sum = sum;
            _weight = weight;
        }

        public List<FaceSighting> Sightings { get; }

        public HashSet<Node> Conflicts { get; } = [];

        public static Node Merge(Node left, Node right)
        {
            var sum = (float[])left._sum.Clone();
            VectorMath.AddScaled(sum, right._sum, 1);
            var merged = new Node([.. left.Sightings, .. right.Sightings], sum, left._weight + right._weight);
            merged.Conflicts.UnionWith(left.Conflicts);
            merged.Conflicts.UnionWith(right.Conflicts);
            left.Detach();
            right.Detach();
            foreach (var conflict in merged.Conflicts)
            {
                conflict.Conflicts.Add(merged);
            }

            return merged;
        }

        public float SimilarityTo(Node other) => VectorMath.Dot(_sum, other._sum) / (_weight * other._weight);

        public void Detach()
        {
            foreach (var conflict in Conflicts)
            {
                conflict.Conflicts.Remove(this);
            }
        }
    }
}
