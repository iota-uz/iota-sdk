package chatthread_test

import (
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/modules/crm/domain/aggregates/chat"
	"github.com/iota-uz/iota-sdk/modules/website/domain/entities/chatthread"
	"github.com/stretchr/testify/require"
)

// The messages table keeps milliseconds, so a message sent right after the
// thread was created comes back up to half a millisecond older than it was.
func TestChatThread_KeepsAMessageSentInItsFirstMillisecond(t *testing.T) {
	t.Parallel()
	for range 200 {
		empty := chatthread.New(1, nil)
		sentAt := time.Now().Round(time.Millisecond)
		thread := chatthread.New(1, []chat.Message{chat.NewMessage("Hello", chat.NewMember(chat.NewClientSender(1, 1, "A", "B"), chat.WebsiteTransport), chat.WithMessageCreatedAt(sentAt))}, chatthread.WithTimestamp(empty.Timestamp()))
		require.Len(t, thread.Messages(), 1)
		time.Sleep(50 * time.Microsecond)
	}
}
