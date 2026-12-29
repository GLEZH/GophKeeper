package records

import (
	"context"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
)

type store interface {
	Save(ctx context.Context, userID user.ID, id record.ID, payload []byte, version int64) (record.Record, error)
	Delete(ctx context.Context, userID user.ID, id record.ID, version int64) (record.Record, error)
	Get(ctx context.Context, userID user.ID, id record.ID) (record.Record, error)
	Changes(ctx context.Context, userID user.ID, since int64) ([]record.Record, int64, error)
}
