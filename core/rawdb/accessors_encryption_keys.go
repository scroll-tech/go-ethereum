package rawdb

import (
	"bytes"
	"fmt"
	"math/big"

	"github.com/scroll-tech/go-ethereum/core/types"
	"github.com/scroll-tech/go-ethereum/ethdb"
	"github.com/scroll-tech/go-ethereum/log"
	"github.com/scroll-tech/go-ethereum/rlp"
)

// WriteEncryptionKey writes an encryption key to the database.
// Keys should be written in order by keyId for consistency.
func WriteEncryptionKey(db ethdb.KeyValueWriter, key types.EncryptionKey) {
	bytes, err := rlp.EncodeToBytes(key)
	if err != nil {
		log.Crit("Failed to RLP encode encryption key", "keyId", key.KeyId, "err", err)
	}
	if err := db.Put(encryptionKeyKey(key.KeyId), bytes); err != nil {
		log.Crit("Failed to store encryption key", "keyId", key.KeyId, "err", err)
	}

	WriteHighestSyncedEncryptionKeyId(db, key.KeyId)

	log.Info("Successfully wrote encryption key to database",
		"keyId", key.KeyId,
		"msgIndex", key.MsgIndex,
		"keyLength", len(key.Key))
}

// WriteEncryptionKeys writes an array of encryption keys to the database.
// Note: pass a db of type `ethdb.Batcher` to batch writes in memory.
func WriteEncryptionKeys(db ethdb.KeyValueWriter, keys []types.EncryptionKey) {
	for _, key := range keys {
		WriteEncryptionKey(db, key)
	}
}

// ReadEncryptionKeyRLP retrieves an encryption key in its raw RLP database encoding.
func ReadEncryptionKeyRLP(db ethdb.Reader, keyId uint64) rlp.RawValue {
	data, err := db.Get(encryptionKeyKey(keyId))
	if err != nil && isNotFoundErr(err) {
		return nil
	}
	if err != nil {
		log.Crit("Failed to load encryption key", "keyId", keyId, "err", err)
	}
	return data
}

// ReadEncryptionKey retrieves the encryption key corresponding to the keyId.
func ReadEncryptionKey(db ethdb.Reader, keyId uint64) *types.EncryptionKey {
	data := ReadEncryptionKeyRLP(db, keyId)
	if len(data) == 0 {
		return nil
	}
	key := new(types.EncryptionKey)
	if err := rlp.Decode(bytes.NewReader(data), key); err != nil {
		log.Crit("Invalid encryption key RLP", "keyId", keyId, "data", data, "err", err)
	}
	return key
}

// WriteHighestSyncedEncryptionKeyId writes the highest synced encryption key ID to the database.
func WriteHighestSyncedEncryptionKeyId(db ethdb.KeyValueWriter, keyId uint64) {
	value := big.NewInt(0).SetUint64(keyId).Bytes()

	if err := db.Put(highestSyncedEncryptionKeyId, value); err != nil {
		log.Crit("Failed to update highest synced encryption key ID", "err", err)
	}
}

// ReadHighestSyncedEncryptionKeyId retrieves the highest synced encryption key ID.
// Returns 0 if no keys have been synced yet (bootstrap mode).
func ReadHighestSyncedEncryptionKeyId(db ethdb.Reader) uint64 {
	id, _ := ReadLatestEncryptionKeyID(db)
	return id
}

// ReadLatestEncryptionKeyID distinguishes the first registration from an empty database.
func ReadLatestEncryptionKeyID(db ethdb.Reader) (uint64, bool) {
	data, err := db.Get(highestSyncedEncryptionKeyId)
	if err != nil && isNotFoundErr(err) {
		return 0, false
	}
	if err != nil {
		log.Crit("Failed to read highest synced encryption key ID from database", "err", err)
	}

	number := new(big.Int).SetBytes(data)
	if !number.IsUint64() {
		log.Crit("Unexpected highest synced encryption key ID in database", "number", number)
	}

	return number.Uint64(), true
}

// NextEncryptionKeyBoundary returns the next registration index or MaxUint64 when none follows.
func NextEncryptionKeyBoundary(db ethdb.Reader, queueIndex uint64) (uint64, error) {
	highestKeyId, registered := ReadLatestEncryptionKeyID(db)
	if !registered {
		return ^uint64(0), nil
	}

	// Find the smallest msgIndex that is > queueIndex
	// Loop backwards: most likely processing recent messages, so next rotation is near the end
	var nextRotationIndex uint64 = ^uint64(0)

	for keyId := highestKeyId; ; keyId-- {
		encKey := ReadEncryptionKey(db, keyId)
		if encKey == nil {
			return 0, fmt.Errorf("missing encryption key in database: keyId %d", keyId)
		}

		// Selection based on msgIndex vs queueIndex (keyId is just for DB access)
		if encKey.MsgIndex > queueIndex {
			// Keep updating - going backwards, we want the smallest one
			nextRotationIndex = encKey.MsgIndex
		}

		// Break at keyId 0 (can't use keyId >= 0 in loop condition with unsigned)
		if keyId == 0 {
			break
		}
	}

	return nextRotationIndex, nil
}
