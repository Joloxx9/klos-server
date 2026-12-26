namespace XRay.Core.Labelling;

/// <summary>Optimal one-to-one assignment (Kuhn-Munkres with potentials, O(n^3)).</summary>
public static class HungarianAssignment
{
    /// <summary>
    /// Pairs rows with columns for the highest total score. Pairs scoring zero or less are left unassigned.
    /// </summary>
    /// <returns>The column for each row, or -1.</returns>
    public static int[] Maximize(double[,] scores)
    {
        var rows = scores.GetLength(0);
        var columns = scores.GetLength(1);
        var size = Math.Max(rows, columns);

        // Arrays are 1-based; index 0 is the algorithm's virtual start.
        var rowPotential = new double[size + 1];
        var columnPotential = new double[size + 1];
        var rowOfColumn = new int[size + 1];
        var previousColumn = new int[size + 1];

        double Cost(int row, int column)
            => row <= rows && column <= columns ? -Math.Max(0, scores[row - 1, column - 1]) : 0;

        for (var row = 1; row <= size; row++)
        {
            rowOfColumn[0] = row;
            var slack = new double[size + 1];
            Array.Fill(slack, double.PositiveInfinity);
            var visited = new bool[size + 1];
            var column = 0;
            do
            {
                visited[column] = true;
                var currentRow = rowOfColumn[column];
                var delta = double.PositiveInfinity;
                var next = 0;
                for (var j = 1; j <= size; j++)
                {
                    if (visited[j])
                    {
                        continue;
                    }

                    var reduced = Cost(currentRow, j) - rowPotential[currentRow] - columnPotential[j];
                    if (reduced < slack[j])
                    {
                        slack[j] = reduced;
                        previousColumn[j] = column;
                    }

                    if (slack[j] < delta)
                    {
                        delta = slack[j];
                        next = j;
                    }
                }

                for (var j = 0; j <= size; j++)
                {
                    if (visited[j])
                    {
                        rowPotential[rowOfColumn[j]] += delta;
                        columnPotential[j] -= delta;
                    }
                    else
                    {
                        slack[j] -= delta;
                    }
                }

                column = next;
            }
            while (rowOfColumn[column] != 0);

            while (column != 0)
            {
                rowOfColumn[column] = rowOfColumn[previousColumn[column]];
                column = previousColumn[column];
            }
        }

        var result = new int[rows];
        Array.Fill(result, -1);
        for (var column = 1; column <= columns; column++)
        {
            var row = rowOfColumn[column];
            if (row <= rows && scores[row - 1, column - 1] > 0)
            {
                result[row - 1] = column - 1;
            }
        }

        return result;
    }
}
