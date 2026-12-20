package sync_service

import (
	"github.com/scroll-tech/go-ethereum/common"
	"github.com/scroll-tech/go-ethereum/core/rawdb"
	"github.com/scroll-tech/go-ethereum/core/types"
	"github.com/scroll-tech/go-ethereum/core/validium"
	"github.com/scroll-tech/go-ethereum/ethdb"
	"github.com/scroll-tech/go-ethereum/log"
)

func missingSequencerKeys(keys []types.EncryptionKey) []uint64 {
	var missing []uint64
	for _, k := range keys {
		if !validium.HasKey(k.Key) {
			missing = append(missing, k.KeyId)
		}
	}
	return missing
}

// Used only by the sync service goroutine.
var missingKeyIDs = map[uint64]struct{}{}

// checkSequencerKeys reports, on a sequencer, registered keys whose private key is not loaded.
// The miner stops including L1 messages at such a key; L2 transactions continue.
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

func logValidiumStatus(keys []types.EncryptionKey) {
	if len(keys) == 0 {
		log.Info("Validium inactive: no encryption key registered on L1",
			"keysLoaded", validium.KeyCount(), "keysRequired", validium.KeysRequired())
		return
	}
	latest := keys[len(keys)-1]
	log.Info("Validium active",
		"fromQueueIndex", keys[0].MsgIndex,
		"latestKeyId", latest.KeyId, "latestKeyFromQueueIndex", latest.MsgIndex,
		"latestPublicKey", common.Bytes2Hex(latest.Key), "latestKeyHeld", validium.HasKey(latest.Key),
		"keysLoaded", validium.KeyCount(), "keysRequired", validium.KeysRequired())
}
