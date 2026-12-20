package sync_service

import (
	"context"
	"math/big"
	"testing"

	ethereum "github.com/scroll-tech/go-ethereum"
	"github.com/scroll-tech/go-ethereum/common"
	"github.com/scroll-tech/go-ethereum/core/rawdb"
	"github.com/scroll-tech/go-ethereum/rollup/l1"

	"github.com/scroll-tech/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

func TestActivationUsesQueueOrderAtRegistration(t *testing.T) {
	k0 := types.Log{BlockNumber: 12, Index: 4}
	a := keyActivation{log: k0, nextIndex: 7}
	for _, event := range []L1MessageQueueQueueTransaction{
		{QueueIndex: 7, Raw: types.Log{BlockNumber: 11, Index: 8}},
		{QueueIndex: 8, Raw: types.Log{BlockNumber: 12, Index: 3}},
		{QueueIndex: 9, Raw: types.Log{BlockNumber: 12, Index: 5}},
		{QueueIndex: 10, Raw: types.Log{BlockNumber: 13}},
	} {
		a.observe(&event)
	}
	require.Equal(t, uint64(9), a.nextIndex)
}

type activationLogClient struct {
	EthClient
	logs []types.Log
}

func (c activationLogClient) ChainID(context.Context) (*big.Int, error)   { return big.NewInt(1), nil }
func (c activationLogClient) BlockNumber(context.Context) (uint64, error) { return 2, nil }
func (c activationLogClient) FilterLogs(_ context.Context, query ethereum.FilterQuery) ([]types.Log, error) {
	var result []types.Log
	for _, l := range c.logs {
		if l.Address == query.Addresses[0] && l.BlockNumber >= query.FromBlock.Uint64() && l.BlockNumber <= query.ToBlock.Uint64() && l.Topics[0] == query.Topics[0][0] {
			result = append(result, l)
		}
	}
	return result, nil
}

func TestSyncMigrationKeyStart(t *testing.T) {
	queue, rollup := common.Address{2}, common.Address{3}
	queueABI, err := L1MessageQueueMetaData.GetAbi()
	require.NoError(t, err)
	queued := queueABI.Events["QueueTransaction"]
	message := func(index, block uint64, position uint) types.Log {
		data, err := queued.Inputs.NonIndexed().Pack(big.NewInt(0), index, big.NewInt(21000), []byte{})
		require.NoError(t, err)
		return types.Log{Address: queue, BlockNumber: block, Index: position, Topics: []common.Hash{queued.ID, {}, {}}, Data: data}
	}
	k0 := l1.ScrollChainValidiumABI.Events["NewEncryptionKey"]
	data, err := k0.Inputs.NonIndexed().Pack(big.NewInt(0), make([]byte, 33))
	require.NoError(t, err)
	client := activationLogClient{logs: []types.Log{
		message(0, 1, 0), message(1, 2, 0),
		{Address: rollup, BlockNumber: 2, Index: 1, Topics: []common.Hash{k0.ID, {}}, Data: data},
		message(2, 2, 2),
	}}
	ctx := context.Background()
	bridge, err := newBridgeClient(ctx, client, 1, 0, common.Address{1}, true, queue, rollup)
	require.NoError(t, err)
	db := rawdb.NewMemoryDatabase()
	defer db.Close()
	service := SyncService{ctx: ctx, db: db, client: bridge, fetchBlockRange: 1}
	service.fetchMessages()
	require.Equal(t, uint64(2), service.latestProcessedBlock)
	require.Equal(t, uint64(2), rawdb.ReadEncryptionKey(db, 0).MsgIndex)
	require.NotNil(t, rawdb.ReadL1Message(db, 2))

	// Replay the registration after later messages have entered the local database.
	service.latestProcessedBlock = 1
	service.fetchMessages()
	require.Equal(t, uint64(2), rawdb.ReadEncryptionKey(db, 0).MsgIndex)
}
