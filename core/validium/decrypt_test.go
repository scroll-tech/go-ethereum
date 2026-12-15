package validium

import (
	"bytes"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/scroll-tech/go-ethereum/common"
	"github.com/scroll-tech/go-ethereum/common/hexutil"
	"github.com/scroll-tech/go-ethereum/core/types"

	ecies "github.com/scroll-tech/ecies-go/v2"
)

// resetKeyState resets global key state to avoid test pollution
func resetKeyState() {
	lock.Lock()
	defer lock.Unlock()
	sequencerKeys = nil
}

// rewriteVector is one shared test vector. The prover runs the same files
// (validium-migration/rewrite-tests in the migration repo generates them).
type rewriteVector struct {
	Name    string `json:"name"`
	Message struct {
		QueueIndex uint64         `json:"queueIndex"`
		Sender     common.Address `json:"sender"`
		Target     common.Address `json:"target"`
		Value      *hexutil.Big   `json:"value"`
		GasLimit   uint64         `json:"gasLimit"`
		Data       hexutil.Bytes  `json:"data"`
	} `json:"message"`
	PrivateKey hexutil.Bytes `json:"privateKey"`
	NoKey      bool          `json:"noKey"`
	Expect     struct {
		Kind   string        `json:"kind"`
		Data   hexutil.Bytes `json:"data"`
		Reason Reason        `json:"reason"`
	} `json:"expect"`
}

func TestRewriteVectors(t *testing.T) {
	defer resetKeyState()

	files, err := filepath.Glob("testdata/rewrite/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no vectors: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var vectors []rewriteVector
		if err := json.Unmarshal(raw, &vectors); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		for _, v := range vectors {
			t.Run(v.Name, func(t *testing.T) {
				key := ecies.NewPrivateKeyFromBytes(v.PrivateKey)
				if v.NoKey {
					SetSequencerKeys(nil)
				} else {
					SetSequencerKeys([]*ecies.PrivateKey{key})
				}
				target := v.Message.Target
				msg := &types.L1MessageTx{
					QueueIndex: v.Message.QueueIndex,
					Gas:        v.Message.GasLimit,
					To:         &target,
					Value:      v.Message.Value.ToInt(),
					Data:       v.Message.Data,
					Sender:     v.Message.Sender,
				}

				data, reason, err := RewriteL1Message(msg, key.PublicKey.Bytes(true))
				kind := "rewritten"
				switch {
				case err != nil && v.Expect.Kind == "stop":
					return
				case err != nil:
					t.Fatalf("unexpected error: %v", err)
				case reason != ReasonNone:
					kind = "unchanged"
				}
				if kind != v.Expect.Kind || reason != v.Expect.Reason {
					t.Fatalf("got %s %q, want %s %q", kind, reason, v.Expect.Kind, v.Expect.Reason)
				}
				if !bytes.Equal(data, v.Expect.Data) {
					t.Fatalf("data differs:\n got %x\nwant %x", data, v.Expect.Data)
				}
				if kind == "unchanged" && len(data) > 0 && &data[0] != &msg.Data[0] {
					t.Fatal("unchanged data must be the original slice, not a new encoding")
				}
			})
		}
	}
}

// TestRewriteEciesJS decrypts a recipient that eciesjs encrypted: a check that does not depend on the vector generator.
func TestRewriteEciesJS(t *testing.T) {
	defer resetKeyState()

	testKey, _ := ecies.NewPrivateKeyFromHex("32d11e92cdb5ed666faa2ec639a03c63dfd730b6ae41f1306a59f1d1e9201b59")
	SetSequencerKeys([]*ecies.PrivateKey{testKey})

	recipient := common.HexToAddress("127b15f37acbeaa4188a3388689445ae892787bc")
	ciphertext := common.Hex2Bytes("047228ab6bed95b93ceef9a64da739375952d1c53cf3dd9a20b76821d74f393dd1a8cd854afd67d8ad5dc0672314c5c059d7b3ba1479fe1efc522b3049351969da362cabc57d7a99446e4341ad6fce79a38b6ed3cc1bb6b51858660b3f365cf45ceea21a1ea08aa65a4107d8cc27c5462153321e27")

	token, l2Token, from := common.HexToAddress("0x01"), common.HexToAddress("0x02"), common.HexToAddress("0x03")
	encrypted, err := bridgeABI.Pack("finalizeDepositERC20Encrypted", token, l2Token, from, ciphertext, big.NewInt(5), []byte{})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := bridgeABI.Pack("finalizeDepositERC20", token, l2Token, from, recipient, big.NewInt(5), []byte{})
	if err != nil {
		t.Fatal(err)
	}
	pack := func(inner []byte) []byte {
		data, err := bridgeABI.Pack("relayMessage", common.HexToAddress("0x04"), common.HexToAddress("0x05"), big.NewInt(0), big.NewInt(7), inner)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}

	to := common.HexToAddress("0x06")
	msg := &types.L1MessageTx{Sender: MessengerAlias, To: &to, Value: new(big.Int), Data: pack(encrypted)}
	data, reason, err := RewriteL1Message(msg, testKey.PublicKey.Bytes(true))
	if err != nil || reason != ReasonNone {
		t.Fatalf("got reason %q, err %v", reason, err)
	}
	if !bytes.Equal(data, pack(plain)) {
		t.Fatalf("got %x, want %x", data, pack(plain))
	}
}

func TestGetKeyByPubKeyMultipleKeys(t *testing.T) {
	defer resetKeyState()

	key0, _ := ecies.GenerateKey()
	key1, _ := ecies.GenerateKey()
	SetSequencerKeys([]*ecies.PrivateKey{key0, key1})

	for i, k := range []*ecies.PrivateKey{key0, key1} {
		if _, err := GetKeyByPubKey(k.PublicKey.Bytes(true)); err != nil {
			t.Errorf("key %d: %v", i, err)
		}
	}
	unknown, _ := ecies.GenerateKey()
	if _, err := GetKeyByPubKey(unknown.PublicKey.Bytes(true)); err == nil {
		t.Error("expected an error for an unknown public key")
	}
}
