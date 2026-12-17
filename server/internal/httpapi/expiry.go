package httpapi

import (
	"context"
	"time"

	"github.com/unownone/jobos/server/internal/store"
)

func applyExpiry(j *store.Job, args map[string]any, from, role string) error {
	at := time.Now().UTC()
	raw, explicit := args["expires_at"]
	packet, _ := args["apply_packet"].(map[string]any)
	if d, ok := packet["deadline"]; ok && !explicit && strAny(d) != "" {
		raw = d
		explicit = true
	}
	if explicit {
		if role != "discovery" && role != "admin" && role != "apply" {
			return errString("expiry is outside this lane")
		}
		end := store.Deadline(strAny(raw))
		if end.IsZero() {
			return errString("expires_at requires RFC3339 or YYYY-MM-DD")
		}
		j.ExpiresAt = end.Format(time.RFC3339)
		j.ExpirySource = "employer"
	}
	j.SetExpiry(at)
	if j.Status == "closed_expired" && from != "closed_expired" && j.ExpiresAt > now() {
		j.ExpiresAt = now()
		j.ExpirySource = "employer"
	}
	if args["verified_open"] == true {
		if from != "expired" || j.Status != "discovered" || role != "discovery" && role != "admin" || str(args, "notes") == "" {
			return errString("verified_open requires discovery, expired to discovered, and verification notes")
		}
		if !explicit {
			j.ExpiresAt = at.Add(7 * 24 * time.Hour).Format(time.RFC3339)
			j.ExpirySource = "verified"
			j.Refresh(at)
		}
	}
	if from != "" && from != "closed_expired" && j.Status == "closed_expired" && str(args, "notes") == "" {
		return errString("record closure evidence in notes")
	}
	if from == "expired" && j.Status == "discovered" && (j.Freshness == "stale" || !explicit && args["verified_open"] != true) {
		return errString("verify before reopening: provide a future expires_at or verified_open and notes")
	}
	if j.Status == "expired" && j.ExpiresAt > at.Format(time.RFC3339) {
		return errString("expiry is in the future; use discovered when reopening")
	}
	previous := store.Job{Status: from}
	if previous.PendingListing() && j.Freshness == "stale" && (j.Status == "applied" || j.Status == "outreach_ready") {
		return errString("listing expired")
	}
	if j.PendingListing() && j.Freshness == "stale" {
		j.Status = "expired"
	}
	return nil
}

func (s *Server) SweepExpiry(ctx context.Context) error {
	accounts, err := s.DB.ExpireJobs(ctx, time.Now())
	for a := range accounts {
		s.bumpRev(a)
		_ = s.Cache.DeletePrefix(ctx, "jobs:"+a+":")
		_ = s.Cache.DeletePrefix(ctx, "metrics:"+a)
		s.RT.Publish(a, "job", map[string]any{"action": "expire"})
	}
	return err
}
