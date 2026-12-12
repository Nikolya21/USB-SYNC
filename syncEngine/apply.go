package syncEngine

import (
	"context"
	"errors"
)

// Apply keeps the original Go API for already approved complete snapshots.
// The application uses Apply(ctx, paths, plan, confirmDeletes, guard) below
// the preview so that the initial full copy and explicit deletion check apply.
// The old optional scanner cache is not part of the publication protocol.
func (p *PreparedSync) Apply(ctx context.Context, localDir, usbDir, basePath, _ string, checkBinding func() error) (SyncStats, error) {
	if err := ctx.Err(); err != nil {
		return SyncStats{}, err
	}
	if p == nil || p.Remote == nil || len(p.Plan.Conflicts) != 0 || len(p.Plan.Operations) == 0 {
		return SyncStats{}, ErrStalePlan
	}
	if p.Remote.MetadataOnly {
		return SyncStats{}, ErrMetadataOnly
	}
	result, err := Apply(ctx, Paths{Local: localDir, USB: usbDir, Base: basePath}, p, true, checkBinding)
	if err == nil && result.Warning != "" {
		err = errors.New(result.Warning)
	}
	return result.SyncStats, err
}

func (s Summary) stats(p *PreparedSync) SyncStats {
	var stats SyncStats
	for _, op := range s.Operations {
		if op.Action == DeleteLocal || op.Action == DeleteRemote {
			stats.Deleted++
			continue
		}
		prior := p.Local.Entries
		if op.Action == Upload {
			prior = physicalFiles(p)
		}
		if _, ok := prior[op.Path]; ok {
			stats.Updated++
		} else {
			stats.Created++
		}
	}
	return stats
}
