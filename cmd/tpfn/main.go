// Command tpfn is the command-line tool for TapFun publishers.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/tapfuncojp/tapfun-cli/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Execute(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
