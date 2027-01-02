package cmd

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/jf-tech/go-corelib/jsons"
	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:  "op",
	Long: "op is a CLI of omniparser that ingests data input (such as CSV/XML/JSON/EDI/etc) and transforms into desired output by a schema.",
}

func init() {
	rootCmd.AddCommand(transformCmd)
	rootCmd.AddCommand(serverCmd)
}

type buildInfo struct {
	BuildSHA  string
	BuildTime string
}

var build buildInfo

// Execute executes the root command.
func Execute(commit, epoch string) error {
	build = buildInfo{
		BuildSHA:  commit,
		BuildTime: epoch,
	}
	// epoch is not a number if the binary is built without the -ldflags in cli.sh.
	if epochSec, err := strconv.ParseInt(epoch, 10, 64); err == nil {
		build.BuildTime = time.Unix(epochSec, 0).UTC().Format(time.RFC3339)
	}
	return rootCmd.Execute()
}

// prettyJSON does the same as jsons.BPJ, except that it keeps the numbers as they are: jsons.BPJ
// decodes them to float64, which rounds integers beyond 2^53.
func prettyJSON(jsonStr string) string {
	d := json.NewDecoder(strings.NewReader(jsonStr))
	d.UseNumber()
	var v interface{}
	if err := d.Decode(&v); err != nil {
		return "{}"
	}
	return jsons.BPM(v)
}
