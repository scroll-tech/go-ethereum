package sync_service

import (
	"github.com/scroll-tech/go-ethereum/common"
	"github.com/scroll-tech/go-ethereum/core/rawdb"
	"github.com/scroll-tech/go-ethereum/core/types"
	"github.com/scroll-tech/go-ethereum/core/validium"
	"github.com/scroll-tech/go-ethereum/ethdb"
	"github.com/scroll-tech/go-ethereum/log"
)

// missingSequencerKeys returns the ids of the keys whose private key is not loaded.
func missingSequencerKeys(keys []types.EncryptionKey) []uint64 {
	var missing []uint64
	for _, k := range keys {
		if !validium.HasKey(k.Key) {
			missing = append(missing, k.KeyId)
		}
	}
	return missing
}

// missingKeyIDs holds the registered keys without a private key, for the gauge. Only the sync
// service's goroutine uses it (Start runs the first check before it starts that goroutine).
var missingKeyIDs = map[uint64]struct{}{}

// checkSequencerKeys reports, on a sequencer, every registered key whose private key is not
// loaded. Without it the sequencer stops including L1 messages at the key's message index (the
// miner's own check). The node keeps running: L2 transactions continue.
func checkSequencerKeys(keys []types.EncryptionKey) {
	if !validium.KeysRequired() || len(keys) == 0 {
		return
	}
	for _, id := range missingSequencerKeys(keys) {
		missingKeyIDs[id] = struct{}{}
	}
	encryptionKeysMissingGauge.Update(int64(len(missingKeyIDs)))
	for _, k := range keys {
		if validium.HasKey(k.Key) {
			continue
		}
		log.Error("Registered encryption key has no private key on this sequencer: L1 message inclusion stops at its message index. Add the key and restart",
			"keyId", k.KeyId, "msgIndex", k.MsgIndex, "publicKey", common.Bytes2Hex(k.Key))
	}
}

// readEncryptionKeys returns every registered key in the database, in key id order.
func readEncryptionKeys(db ethdb.Reader) []types.EncryptionKey {
	latest, registered := rawdb.ReadLatestEncryptionKeyID(db)
	if !registered {
		return nil
	}
	keys := make([]types.EncryptionKey, 0, latest+1)
	for id := uint64(0); id <= latest; id++ {
		if k := rawdb.ReadEncryptionKey(db, id); k != nil {
			keys = append(keys, *k)
		}
	}
	return keys
}
