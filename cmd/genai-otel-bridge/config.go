// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/rknightion/genai-otel-bridge/internal/app"
)

const defaultConfigPath = "/etc/genai-otel-bridge/config.yaml"

const configUsage = `Usage: genai-otel-bridge config COMMAND [options]
  validate [--config FILE]                Validate and assemble offline
  explain  [--config FILE] [--tenant ID]  Show effective collection settings
  migrate  [--config FILE]                Write checked version 2 YAML to stdout
  example  --source portkey               Write a starter configuration to stdout
  schema                                  Write the editor JSON schema to stdout

FILE may also be a positional argument. The default is ` + defaultConfigPath + ".\n"

func runConfig(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = io.WriteString(stderr, configUsage)
		return 2
	}
	cmd, args := args[0], args[1:]
	fs := flag.NewFlagSet("config "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = io.WriteString(stderr, configUsage) }

	var file, tenant, provider string
	switch cmd {
	case "-h", "--help":
		_, _ = io.WriteString(stdout, configUsage)
		return 0
	case "validate", "explain", "migrate":
		// Accept the file on either side of --tenant, but only once.
		if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			file, args = args[0], args[1:]
		} else {
			fs.StringVar(&file, "config", "", "config file")
		}
		if cmd == "explain" {
			fs.StringVar(&tenant, "tenant", "", "tenant ID")
		}
	case "example":
		fs.StringVar(&provider, "source", "", "source type")
	case "schema":
	default:
		fs.Usage()
		return 2
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() == 1 && fs.Lookup("config") != nil && file == "" {
		file = fs.Arg(0)
	} else if fs.NArg() > 0 {
		fs.Usage()
		return 2
	}
	emptyFlag := false
	fs.Visit(func(f *flag.Flag) { emptyFlag = emptyFlag || f.Value.String() == "" })
	if emptyFlag || cmd == "example" && provider == "" {
		fs.Usage()
		return 2
	}
	if file == "" {
		file = defaultConfigPath
	}
	if cmd == "validate" {
		return runValidateConfig(file, stdout, stderr)
	}
	var out []byte
	var err error
	switch cmd {
	case "example":
		out, err = app.ConfigExample(provider)
	case "schema":
		out = app.ConfigSchema()
	case "explain", "migrate":
		// Assembly warnings can identify other tenants or contain field names.
		// Only the selected report or migration result belongs on this path.
		logger := slog.Default()
		slog.SetDefault(slog.New(slog.DiscardHandler))
		defer slog.SetDefault(logger)
		var raw []byte
		raw, err = os.ReadFile(file) //nolint:gosec // G304: operator-specified config file.
		if err == nil {
			if cmd == "explain" {
				out, err = app.ExplainConfig(raw, tenant)
			} else {
				out, err = app.MigrateConfig(raw)
			}
		}
	}
	if err == nil {
		_, err = stdout.Write(out)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "config %s: %v\n", cmd, err)
		return 1
	}
	return 0
}
