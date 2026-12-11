package netsync

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/taytr-llc/slug/chaincfg/v2"
	"github.com/taytr-llc/slug/chainhash/v2"
	"github.com/taytr-llc/slug/peer"
	"github.com/taytr-llc/slug/wire/v2"
)

// connectedSchedulerPeer exercises the scheduler's real Connected check. The
// outbound protocol negotiation waits on the pipe until test cleanup; no peer
// internals are changed and no external listener or network access is needed.
func connectedSchedulerPeer(t *testing.T, sm *SyncManager) *peer.Peer {
	t.Helper()
	p, err := peer.NewOutboundPeer(&peer.Config{
		ChainParams: sm.chainParams,
	}, "127.0.0.1:29333")
	require.NoError(t, err)
	local, remote := net.Pipe()
	p.AssociateConnection(local)
	t.Cleanup(func() {
		p.Disconnect()
		_ = remote.Close()
	})
	require.True(t, p.Connected())
	p.UpdateLastBlockHeight(100)
	sm.peerStates[p] = &peerSyncState{
		syncCandidate:   true,
		requestedTxns:   make(map[chainhash.Hash]struct{}),
		requestedBlocks: make(map[chainhash.Hash]struct{}),
	}
	return p
}

func TestHeaderSchedulerYieldsWithBusyInput(t *testing.T) {
	sm, cleanup := makeMockSyncManager(t, &chaincfg.MainNetParams)
	t.Cleanup(cleanup)
	p := connectedSchedulerPeer(t, sm)
	sm.syncPeer, sm.ibdMode = p, true

	// Warm only the digest cache, not the chain index. Header 1 advances the
	// chain on the first turn; header 2 advances it only at batch completion.
	// Replays model the cheap-to-send attack and keep this test bounded even
	// though it exercises a maximum-sized protocol response.
	fixture := loadHeaders(t)
	fixture[0].BlockHash()
	fixture[1].BlockHash()
	headers := wire.NewMsgHeaders()
	for i := 0; i < wire.MaxBlockHeadersPerMsg-1; i++ {
		require.NoError(t, headers.AddBlockHeader(fixture[0]))
	}
	require.NoError(t, headers.AddBlockHeader(fixture[1]))
	completed := make(chan struct{})
	work := &headersMsg{headers: headers, peer: p, reply: completed}

	// Queue the header work followed by far more ordinary requests than
	// the batch has turns, all before the handler starts. The input queue
	// is then busy for the whole batch no matter how goroutines are
	// scheduled; a producer goroutine refilling a small queue can fall
	// behind on a loaded machine, leaving the handler an empty queue.
	// Replies are unbuffered, just like SyncPeerID, so the handler blocks
	// on each one until this test receives it.
	turns := (len(headers.Headers) + headersPerTurn - 1) / headersPerTurn
	replies := make([]chan int32, 4*turns)
	sm.msgChan = make(chan interface{}, 1+len(replies))
	sm.msgChan <- work
	for i := range replies {
		replies[i] = make(chan int32)
		sm.msgChan <- getSyncPeerMsg{reply: replies[i]}
	}

	// Release any ordinary reply sends still pending, in order, so Stop
	// can join the handler on an assertion failure or after completion.
	served := 0
	t.Cleanup(func() {
		stopDrain := make(chan struct{})
		drainDone := make(chan struct{})
		go func() {
			defer close(drainDone)
			for _, reply := range replies[served:] {
				select {
				case <-reply:
				case <-stopDrain:
					return
				}
			}
		}()
		_ = sm.Stop()
		close(stopDrain)
		<-drainDone
	})
	sm.Start()

	// A query counts as interleaved only if the best header height is 1
	// both before this test can receive its reply and after it did. The
	// height only grows, so it was exactly 1 when the handler, blocked on
	// the reply send, served the query: after at least one header turn and
	// before the final one. The query alone cannot prove that, because
	// the handler may run header turns between a reply and the next read.
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	interleaved := 0
	for {
		_, before := sm.chain.BestHeader()
		var reply chan int32
		if served < len(replies) {
			reply = replies[served]
		}
		select {
		case <-reply:
			served++
			_, after := sm.chain.BestHeader()
			if before == 1 && after == 1 {
				interleaved++
			}
		case <-completed:
			require.Positive(t, interleaved,
				"ordinary queries must run after header work "+
					"starts and before it completes (%d of %d "+
					"served)", served, len(replies))
			require.Equal(t, len(headers.Headers), work.next,
				"continuations must finish despite a busy input queue")
			_, height := sm.chain.BestHeader()
			require.Equal(t, int32(2), height)
			require.True(t, p.Connected(), "valid replay must not disconnect the peer")
			return
		case <-deadline.C:
			t.Fatalf("header work did not complete (%d of %d "+
				"queries served)", served, len(replies))
		}
	}
}

func TestHeaderSchedulerDiscardsDisconnectedPeer(t *testing.T) {
	sm, cleanup := makeMockSyncManager(t, &chaincfg.MainNetParams)
	t.Cleanup(cleanup)
	p := connectedSchedulerPeer(t, sm)
	p.Disconnect()
	sm.Start()
	t.Cleanup(func() { _ = sm.Stop() })

	// Accessing the nil header would panic if a disconnected batch reaches
	// validation. Queue the work directly so the new QueueHeaders disconnect
	// escape cannot hide a scheduler regression by declining the enqueue.
	// Completion must still release an already waiting receive callback.
	completed := make(chan struct{})
	sm.msgChan <- &headersMsg{
		headers: &wire.MsgHeaders{Headers: []*wire.BlockHeader{nil}},
		peer:    p,
		reply:   completed,
	}
	select {
	case <-completed:
	case <-time.After(5 * time.Second):
		t.Fatal("disconnected peer left its header callback blocked")
	}
	_, height := sm.chain.BestHeader()
	require.Zero(t, height)
}
