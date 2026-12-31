package cli

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/EiloPike/Tunno/internal/daemon"
	"github.com/EiloPike/Tunno/internal/model"
	"github.com/spf13/cobra"
)

func newSQLCmd(opts *rootOpts) *cobra.Command {
	var limit int
	var format string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "sql <alias> <query>",
		Short: "Execute a SQL query on ClickHouse, MySQL, or PostgreSQL",
		Args:  cobra.ExactArgs(2),
		RunE: withClient(opts, "cli", func(cmd *cobra.Command, args []string, client *daemon.Client) error {
			if asJSON {
				format = "json"
			}
			format = strings.ToLower(strings.TrimSpace(format))
			if format != "table" && format != "json" && format != "csv" {
				return fmt.Errorf("invalid format %q (expected table, json, or csv)", format)
			}
			res, err := client.SQLQuery(cmd.Context(), args[0], args[1], limit)
			if err != nil {
				return err
			}
			switch format {
			case "json":
				return writeJSONOut(cmd.OutOrStdout(), res)
			case "csv":
				return writeSQLCSV(cmd.OutOrStdout(), res)
			default:
				if err := writeSQLTable(cmd.OutOrStdout(), res); err != nil {
					return err
				}
				if res.Truncated && res.Hint != "" {
					fmt.Fprintf(cmd.ErrOrStderr(), "[truncated] %s\n", res.Hint)
				}
				return nil
			}
		}),
	}
	cmd.Flags().IntVar(&limit, "limit", 200, "Maximum number of rows to return")
	cmd.Flags().StringVar(&format, "format", "table", "Output format: table, json, or csv")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Shorthand for --format json")
	return cmd
}

func newSchemaCmd(opts *rootOpts) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "schema <alias> [database] [table]",
		Short: "Inspect databases, tables, or table DDL on a SQL connection",
		Args:  cobra.RangeArgs(1, 3),
		RunE: withClient(opts, "cli", func(cmd *cobra.Command, args []string, client *daemon.Client) error {
			var database, table string
			if len(args) >= 2 {
				database = args[1]
			}
			if len(args) >= 3 {
				table = args[2]
			}
			res, err := client.SQLSchema(cmd.Context(), args[0], database, table)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSONOut(cmd.OutOrStdout(), res)
			}
			out := cmd.OutOrStdout()
			if len(res.Databases) > 0 {
				fmt.Fprintln(out, "DATABASES:")
				for _, db := range res.Databases {
					fmt.Fprintf(out, "  %s\n", db)
				}
			}
			if len(res.Tables) > 0 {
				tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
				fmt.Fprintln(tw, "TABLE\tENGINE\tROWS\tCOMMENT")
				for _, t := range res.Tables {
					fmt.Fprintf(tw, "%s\t%s\t%d\t%s\n", t.Name, t.Engine, t.Rows, t.Comment)
				}
				_ = tw.Flush()
			}
			if res.CreateTable != "" {
				fmt.Fprintln(out, res.CreateTable)
			}
			if len(res.Columns) > 0 {
				tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
				fmt.Fprintln(tw, "COLUMN\tTYPE\tNULLABLE\tDEFAULT\tCOMMENT")
				for _, c := range res.Columns {
					fmt.Fprintf(tw, "%s\t%s\t%v\t%s\t%s\n", c.Name, c.Type, c.Nullable, c.Default, c.Comment)
				}
				_ = tw.Flush()
			}
			if len(res.Indexes) > 0 {
				fmt.Fprintln(out, "\nINDEXES:")
				for _, idx := range res.Indexes {
					fmt.Fprintf(out, "  %s: %s\n", idx.Name, idx.Definition)
				}
			}
			return nil
		}),
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output schema as JSON")
	return cmd
}

func formatCells(row []any) []string {
	cells := make([]string, len(row))
	for i, v := range row {
		if v == nil {
			cells[i] = "NULL"
		} else {
			cells[i] = fmt.Sprint(v)
		}
	}
	return cells
}

func writeSQLTable(w io.Writer, res *model.SQLResult) error {
	if len(res.Columns) == 0 {
		fmt.Fprintf(w, "(%d rows, %dms)\n", res.RowCount, res.DurationMs)
		return nil
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(res.Columns, "\t"))
	for _, row := range res.Rows {
		fmt.Fprintln(tw, strings.Join(formatCells(row), "\t"))
	}
	return tw.Flush()
}

func writeSQLCSV(w io.Writer, res *model.SQLResult) error {
	cw := csv.NewWriter(w)
	if len(res.Columns) > 0 {
		if err := cw.Write(res.Columns); err != nil {
			return err
		}
	}
	for _, row := range res.Rows {
		if err := cw.Write(formatCells(row)); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
