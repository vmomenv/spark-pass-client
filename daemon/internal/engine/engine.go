package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"spark-pass-deepin-sync-daemon/internal/api"
	"spark-pass-deepin-sync-daemon/internal/dbus"
	"spark-pass-deepin-sync-daemon/internal/modules"
	"spark-pass-deepin-sync-daemon/internal/state"
)

type API interface {
	Get(ctx context.Context, module string) (*api.Record, error)
	Put(ctx context.Context, module string, baseRevision int64, data json.RawMessage) (*api.Record, error)
}

type Modules interface {
	Read(ctx context.Context, module string) (json.RawMessage, error)
	Write(ctx context.Context, module string, data json.RawMessage) error
}

type Engine struct {
	API     API
	Modules Modules
	State   *state.State
	Logger  *slog.Logger
	OnState func(dbus.IntString)
	OnLast  func(uint64)
}

type Outcome struct {
	State  dbus.IntString
	Failed []string
}

func (e *Engine) SyncOnce(ctx context.Context) Outcome {
	if e.State == nil || !e.State.IsEnabled() {
		return Outcome{State: dbus.IntString{State: dbus.StateSuccess, Description: "disabled"}}
	}

	logger := e.Logger
	if logger == nil {
		logger = slog.Default()
	}

	e.publish(dbus.IntString{State: dbus.StateSyncing, Description: "syncing"})

	var failed []string
	for _, module := range modules.Order {
		if !e.State.Module(module) {
			continue
		}
		if err := e.syncModule(ctx, module); err != nil {
			logger.Warn("module sync failed", "module", module, "error", err)
			failed = append(failed, module)
		}
	}

	code := dbus.StateSuccess
	description := "success"
	if len(failed) > 0 {
		code = dbus.StateFailed
		description = "failed"
	}
	outcome := Outcome{
		State:  dbus.IntString{State: code, Description: description},
		Failed: failed,
	}

	last := time.Now().Unix()
	e.State.SetLastSync(last)
	if err := e.State.Save(); err != nil {
		logger.Warn("save sync state failed", "error", err)
	}
	e.publish(outcome.State)
	if e.OnLast != nil {
		e.OnLast(uint64(last))
	}

	return outcome
}

func (e *Engine) syncModule(ctx context.Context, module string) error {
	local, err := e.Modules.Read(ctx, module)
	if err != nil {
		if errors.Is(err, modules.ErrUnavailable) {
			return nil
		}
		return err
	}

	localHash := hash(local)
	storedHash := e.State.HashFor(module)
	revision := e.State.RevisionFor(module)

	if storedHash == "" {
		remote, err := e.API.Get(ctx, module)
		if err != nil {
			return err
		}
		if remote != nil {
			data, err := modules.CanonicalizeJSON(remote.Data)
			if err != nil {
				return err
			}
			if err := e.Modules.Write(ctx, module, data); err != nil {
				return err
			}
			e.State.SetRevision(module, remote.Revision, hash(data))
			return nil
		}
		return e.upload(ctx, module, local, revision)
	}

	if localHash != storedHash {
		return e.upload(ctx, module, local, revision)
	}

	remote, err := e.API.Get(ctx, module)
	if err != nil {
		return err
	}
	if remote == nil || remote.Revision <= revision {
		return nil
	}

	data, err := modules.CanonicalizeJSON(remote.Data)
	if err != nil {
		return err
	}
	if err := e.Modules.Write(ctx, module, data); err != nil {
		return err
	}
	e.State.SetRevision(module, remote.Revision, hash(data))
	return nil
}

func (e *Engine) upload(ctx context.Context, module string, local json.RawMessage, baseRevision int64) error {
	record, err := e.API.Put(ctx, module, baseRevision, local)
	if err != nil {
		var apiErr *api.APIError
		if !errors.As(err, &apiErr) || apiErr.Status != 409 || apiErr.Current == nil {
			return err
		}
		record, err = e.API.Put(ctx, module, apiErr.Current.Revision, local)
		if err != nil {
			return fmt.Errorf("retry after conflict: %w", err)
		}
	}
	if record == nil {
		return fmt.Errorf("upload %s returned no record", module)
	}
	e.State.SetRevision(module, record.Revision, hash(local))
	return nil
}

func (e *Engine) publish(state dbus.IntString) {
	if e.OnState != nil {
		e.OnState(state)
	}
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
