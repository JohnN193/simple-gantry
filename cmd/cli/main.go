package main

import (
	"context"
	"simpleganty"
	"go.viam.com/rdk/logging"
	"go.viam.com/rdk/resource"
	sw "go.viam.com/rdk/components/switch"
)

func main() {
	err := realMain()
	if err != nil {
		panic(err)
	}
}

func realMain() error {
	ctx := context.Background()
	logger := logging.NewLogger("cli")

	deps := resource.Dependencies{}
	// can load these from a remote machine if you need

	cfg := simpleganty.Config{}

	thing, err := simpleganty.NewGantry(ctx, deps, sw.Named("foo"), &cfg, logger)
	if err != nil {
		return err
	}
	defer thing.Close(ctx)

	return nil
}
