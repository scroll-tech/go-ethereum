package sync_service

import (
	"testing"

	ecies "github.com/scroll-tech/ecies-go/v2"

	"github.com/scroll-tech/go-ethereum/core/rawdb"
	"github.com/scroll-tech/go-ethereum/core/types"
	"github.com/scroll-tech/go-ethereum/core/validium"
)

func TestCheckSequencerKeys(t *testing.T) {
	held, err := ecies.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	other, err := ecies.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	validium.SetSequencerKeys([]*ecies.PrivateKey{held})
	t.Cleanup(func() {
		validium.SetSequencerKeys(nil)
		validium.SetKeysRequired(false)
		missingKeyIDs = map[uint64]struct{}{}
	})

	keys := []types.EncryptionKey{
		{KeyId: 0, MsgIndex: 10, Key: held.PublicKey.Bytes(true)},
		{KeyId: 1, MsgIndex: 20, Key: other.PublicKey.Bytes(true)},
	}
	if got := missingSequencerKeys(keys); len(got) != 1 || got[0] != 1 {
		t.Fatalf("missing keys %v, want [1]", got)
	}

	// a follower holds no keys and reports nothing
	validium.SetKeysRequired(false)
	checkSequencerKeys(keys)
	if n := len(missingKeyIDs); n != 0 {
		t.Fatalf("a follower reported %d missing keys", n)
	}

	// a sequencer reports key 1, once, however often it is checked
	validium.SetKeysRequired(true)
	checkSequencerKeys(keys)
	checkSequencerKeys(keys[1:])
	if _, ok := missingKeyIDs[1]; !ok || len(missingKeyIDs) != 1 {
		t.Fatalf("missing keys %v, want key 1 only", missingKeyIDs)
	}
}

func TestReadEncryptionKeys(t *testing.T) {
	db := rawdb.NewMemoryDatabase()
	if got := readEncryptionKeys(db); got != nil {
		t.Fatalf("keys %v before any registration", got)
	}
	k, err := ecies.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	rawdb.WriteEncryptionKeys(db, []types.EncryptionKey{
		{KeyId: 0, MsgIndex: 5, Key: k.PublicKey.Bytes(true)},
		{KeyId: 1, MsgIndex: 9, Key: k.PublicKey.Bytes(true)},
	})
	got := readEncryptionKeys(db)
	if len(got) != 2 || got[0].KeyId != 0 || got[1].MsgIndex != 9 {
		t.Fatalf("keys %+v", got)
	}
}
