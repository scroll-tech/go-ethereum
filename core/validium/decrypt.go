package validium

import (
	"bytes"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/scroll-tech/go-ethereum/accounts/abi"
	"github.com/scroll-tech/go-ethereum/common"
	"github.com/scroll-tech/go-ethereum/core/types"

	ecies "github.com/scroll-tech/ecies-go/v2"
)

// ErrMissingPrivateKey: an L1 message passes rules 1-4, and the operator has not configured the
// private key in force. The sequencer must stop including L1 messages.
var ErrMissingPrivateKey = errors.New("missing private key for encryption key")

// Reason says why RewriteL1Message left a message unchanged. The prover reports the same codes.
type Reason string

// Reasons, in rule order. ReasonNone means the message is rewritten.
const (
	ReasonNone    Reason = ""
	NotMessenger  Reason = "NOT_MESSENGER"
	NotRelay      Reason = "NOT_RELAY"
	NotEncrypted  Reason = "NOT_ENCRYPTED"
	BadCiphertext Reason = "BAD_CIPHERTEXT"
	DecryptFailed Reason = "DECRYPT_FAILED"
)

// MessengerAlias is the L2 alias of the L1 messenger. Only the messenger can queue a message with
// this sender. The prover guest compiles in the same constant; a devnet must put its L1 messenger
// at the mainnet address.
var MessengerAlias = common.HexToAddress("0x7885BcBd5CeCEf1336b5300fb5186A12DDD8c478")

// Ciphertext layout: 0x04 ‖ X ‖ Y ‖ nonce(16) ‖ tag(16) ‖ encrypted address(20).
const ciphertextLength = 1 + 32 + 32 + 16 + 16 + common.AddressLength

var (
	bridgeABI = mustParseABI(`[
	{"name":"relayMessage","type":"function","inputs":[
		{"name":"sender","type":"address"},{"name":"target","type":"address"},
		{"name":"value","type":"uint256"},{"name":"messageNonce","type":"uint256"},
		{"name":"message","type":"bytes"}]},
	{"name":"finalizeDepositERC20","type":"function","inputs":[
		{"name":"token","type":"address"},{"name":"l2Token","type":"address"},
		{"name":"from","type":"address"},{"name":"to","type":"address"},
		{"name":"amount","type":"uint256"},{"name":"l2Data","type":"bytes"}]},
	{"name":"finalizeDepositERC20Encrypted","type":"function","inputs":[
		{"name":"token","type":"address"},{"name":"l2Token","type":"address"},
		{"name":"from","type":"address"},{"name":"to","type":"bytes"},
		{"name":"amount","type":"uint256"},{"name":"l2Data","type":"bytes"}]}]`)

	relayMessage                  = bridgeABI.Methods["relayMessage"]
	finalizeDepositERC20          = bridgeABI.Methods["finalizeDepositERC20"]
	finalizeDepositERC20Encrypted = bridgeABI.Methods["finalizeDepositERC20Encrypted"]

	// secp256k1 field prime.
	fieldPrime, _ = new(big.Int).SetString("fffffffffffffffffffffffffffffffffffffffffffffffffffffffefffffc2f", 16)
)

func mustParseABI(s string) abi.ABI {
	parsed, err := abi.JSON(strings.NewReader(s))
	if err != nil {
		panic(err)
	}
	return parsed
}

// RewriteL1Message applies the validium rewrite rules to an L1 message under the key with the given
// compressed public key. It returns the data to execute, and the reason when that data is msg.Data
// unchanged, byte for byte. It returns ErrMissingPrivateKey only if rules 1-4 pass and the private
// key is not configured.
func RewriteL1Message(msg *types.L1MessageTx, compressedPubKey []byte) ([]byte, Reason, error) {
	relay, deposit, reason := parseEncryptedDeposit(msg)
	if reason != ReasonNone {
		return msg.Data, reason, nil
	}

	key, err := GetKeyByPubKey(compressedPubKey)
	if err != nil {
		return msg.Data, ReasonNone, fmt.Errorf("%w: %v", ErrMissingPrivateKey, err)
	}

	// Rule 5. Rule 4 fixed the length, so the plaintext is always 20 bytes.
	plaintext, err := ecies.Decrypt(key, deposit[3].([]byte))
	if err != nil || len(plaintext) != common.AddressLength {
		return msg.Data, DecryptFailed, nil
	}

	inner, err := finalizeDepositERC20.Inputs.Pack(deposit[0], deposit[1], deposit[2], common.BytesToAddress(plaintext), deposit[4], deposit[5])
	if err != nil {
		return msg.Data, DecryptFailed, nil
	}
	relay[4] = append(append([]byte{}, finalizeDepositERC20.ID...), inner...)
	outer, err := relayMessage.Inputs.Pack(relay...)
	if err != nil {
		return msg.Data, DecryptFailed, nil
	}
	return append(append([]byte{}, relayMessage.ID...), outer...), ReasonNone, nil
}

// parseEncryptedDeposit applies rules 1-4, which need no key. On success it returns the decoded
// relayMessage arguments and the decoded deposit arguments.
func parseEncryptedDeposit(msg *types.L1MessageTx) ([]interface{}, []interface{}, Reason) {
	// Rule 1.
	if msg.Sender != MessengerAlias {
		return nil, nil, NotMessenger
	}

	// Rule 2. The messenger always encodes relayMessage canonically.
	relay, ok := unpack(relayMessage, msg.Data)
	if !ok {
		return nil, nil, NotRelay
	}

	// Rule 3. The inner call must also encode back to the same bytes.
	inner := relay[4].([]byte)
	deposit, ok := unpack(finalizeDepositERC20Encrypted, inner)
	if !ok {
		return nil, nil, NotEncrypted
	}
	canonical, err := finalizeDepositERC20Encrypted.Inputs.Pack(deposit...)
	if err != nil || !bytes.Equal(canonical, inner[4:]) {
		return nil, nil, NotEncrypted
	}

	// Rule 4.
	if !wellFormedCiphertext(deposit[3].([]byte)) {
		return nil, nil, BadCiphertext
	}
	return relay, deposit, ReasonNone
}

// unpack decodes a call to method. It reports false if the selector differs or the arguments do not decode.
func unpack(method abi.Method, data []byte) ([]interface{}, bool) {
	if len(data) < 4 || !bytes.Equal(data[:4], method.ID) {
		return nil, false
	}
	values, err := method.Inputs.Unpack(data[4:])
	if err != nil {
		return nil, false
	}
	return values, true
}

// wellFormedCiphertext checks rule 4 itself, so that no library decides how to read the point.
func wellFormedCiphertext(c []byte) bool {
	if len(c) != ciphertextLength || c[0] != 0x04 {
		return false
	}
	x := new(big.Int).SetBytes(c[1:33])
	y := new(big.Int).SetBytes(c[33:65])
	if x.Cmp(fieldPrime) >= 0 || y.Cmp(fieldPrime) >= 0 {
		return false
	}
	// y² = x³ + 7 (mod p)
	lhs := new(big.Int).Exp(y, big.NewInt(2), fieldPrime)
	rhs := new(big.Int).Exp(x, big.NewInt(3), fieldPrime)
	rhs.Add(rhs, big.NewInt(7)).Mod(rhs, fieldPrime)
	return lhs.Cmp(rhs) == 0
}
