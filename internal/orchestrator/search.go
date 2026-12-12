package orchestrator

import (
	"context"

	"github.com/tk103331/roam/internal/proto"
)

// SearchMessages finds messages in visible threads.
func (s *Service) SearchMessages(ctx context.Context, query string, limit int) ([]proto.MessageHit, error) {
	return s.Store.SearchMessageHits(ctx, query, limit)
}
