package cmd

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExecute_BuildTime(t *testing.T) {
	for _, test := range []struct {
		name     string
		epoch    string
		expected string
	}{
		{name: "epoch set by cli.sh", epoch: "1700000000", expected: "2023-11-14T22:13:20Z"},
		{name: "built without ldflags", epoch: "(unknown)", expected: "(unknown)"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			rootCmd.SetOut(&out)
			rootCmd.SetArgs([]string{"--help"})
			defer func() {
				rootCmd.SetOut(nil)
				rootCmd.SetArgs(nil)
			}()
			assert.NoError(t, Execute("sha", test.epoch))
			assert.Equal(t, buildInfo{BuildSHA: "sha", BuildTime: test.expected}, build)
			assert.Contains(t, out.String(), "op is a CLI of omniparser")
		})
	}
}
