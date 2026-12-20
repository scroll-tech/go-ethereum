package utils

import (
	"testing"

	ecies "github.com/scroll-tech/ecies-go/v2"
	"gopkg.in/urfave/cli.v1"

	"github.com/scroll-tech/go-ethereum/core/validium"
	"github.com/scroll-tech/go-ethereum/eth/ethconfig"
)

// runValidium parses args as geth would and applies setValidium.
func runValidium(t *testing.T, args ...string) {
	t.Helper()
	app := cli.NewApp()
	app.Flags = []cli.Flag{ValidiumModeFlag, ValidiumSequencerKeys, MiningEnabledFlag}
	app.Action = func(ctx *cli.Context) error {
		setValidium(ctx, &ethconfig.Config{})
		return nil
	}
	if err := app.Run(append([]string{"geth"}, args...)); err != nil {
		t.Fatal(err)
	}
}

func TestValidiumKeysFromEnvironment(t *testing.T) {
	key, err := ecies.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		validium.SetSequencerKeys(nil)
		validium.SetKeysRequired(false)
	})

	// a follower: no keys, no --validium, nothing required
	validium.SetSequencerKeys(nil)
	runValidium(t)
	if validium.KeysRequired() || validium.HasKey(key.PublicKey.Bytes(true)) {
		t.Fatal("a node without keys or --mine requires or holds keys")
	}

	// a sequencer: keys from the environment, without --validium
	t.Setenv(ValidiumSequencerKeys.EnvVar, key.Hex())
	runValidium(t, "--mine")
	if !validium.KeysRequired() {
		t.Fatal("a mining node does not require keys")
	}
	if !validium.HasKey(key.PublicKey.Bytes(true)) {
		t.Fatal("the key from the environment is not loaded")
	}
}
