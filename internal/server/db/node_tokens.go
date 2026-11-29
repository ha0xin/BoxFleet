package db

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/haoxin/boxfleet/internal/id"
	store "github.com/haoxin/boxfleet/internal/server/store/sqlc"
	"github.com/haoxin/boxfleet/internal/token"
)

const (
	legacyNodeTokenVerifyLimit      = 3
	nodeTokenLastUsedUpdateInterval = 5 * time.Minute
)

type IssuedNodeToken struct {
	NodeName string
	Token    string
}

// ListNodeNamesWithActiveTokens returns the names of nodes that currently hold a
// non-revoked token. A disabled node still in this set was paused; one absent
// from it was decommissioned (its tokens were revoked).
func (db *DB) ListNodeNamesWithActiveTokens(ctx context.Context) ([]string, error) {
	return db.q.ListNodeNamesWithActiveTokens(ctx)
}

// NodeHasActiveToken reports whether one node currently holds a non-revoked
// token. Used to populate has_active_token on single-node admin responses.
func (db *DB) NodeHasActiveToken(ctx context.Context, name string) (bool, error) {
	rows, err := db.q.ListActiveNodeTokensByNodeName(ctx, normalizeName(name))
	if err != nil {
		return false, err
	}
	return len(rows) > 0, nil
}

func (db *DB) IssueNodeToken(ctx context.Context, nodeName string) (IssuedNodeToken, error) {
	node, err := db.GetNode(ctx, nodeName)
	if err != nil {
		return IssuedNodeToken{}, err
	}
	if node.Status == "disabled" {
		return IssuedNodeToken{}, fmt.Errorf("node %q is disabled", node.Name)
	}
	rawToken, err := token.New()
	if err != nil {
		return IssuedNodeToken{}, err
	}
	tokenDigest, ok := token.Digest(rawToken)
	if !ok {
		return IssuedNodeToken{}, fmt.Errorf("node token is missing digest prefix")
	}
	tokenID, err := id.New("ntok")
	if err != nil {
		return IssuedNodeToken{}, err
	}
	// Tokens are 256-bit random values, so the SHA-256 digest is sufficient
	// without bcrypt CPU overhead.
	if err := db.q.CreateNodeToken(ctx, store.CreateNodeTokenParams{
		ID:          tokenID,
		NodeID:      node.ID,
		TokenHash:   tokenDigest,
		TokenDigest: sql.NullString{String: tokenDigest, Valid: true},
	}); err != nil {
		return IssuedNodeToken{}, err
	}
	return IssuedNodeToken{NodeName: node.Name, Token: rawToken}, nil
}

// ReenrollNode atomically verifies re-enrollment eligibility (pending node, or
// disabled decommissioned node with no active token), revokes any existing
// tokens, transitions a disabled node back to pending, and issues one fresh
// agent token.
func (db *DB) ReenrollNode(ctx context.Context, name string) (Node, IssuedNodeToken, error) {
	var updated Node
	var issued IssuedNodeToken
	err := db.atomic(ctx, func(tx *DB) error {
		node, err := tx.GetNode(ctx, name)
		if err != nil {
			return err
		}
		hasToken, err := tx.NodeHasActiveToken(ctx, node.Name)
		if err != nil {
			return err
		}
		if !(node.Status == "pending" || (node.Status == "disabled" && !hasToken)) {
			return fmt.Errorf("node %q cannot be re-enrolled in status %q", node.Name, node.Status)
		}
		if err := tx.RevokeNodeTokens(ctx, node.Name); err != nil {
			return err
		}
		if node.Status != "pending" {
			if err := tx.SetNodeStatus(ctx, node.Name, "pending"); err != nil {
				return err
			}
			node.Status = "pending"
		}
		tok, err := tx.IssueNodeToken(ctx, node.Name)
		if err != nil {
			return err
		}
		updated = node
		issued = tok
		return nil
	})
	if err != nil {
		return Node{}, IssuedNodeToken{}, err
	}
	return updated, issued, nil
}

// AuthenticateNodeToken verifies a node token presented with either the
// canonical node name or one of its aliases. On success it returns the current
// canonical name.
func (db *DB) AuthenticateNodeToken(ctx context.Context, nodeName, rawToken string) (string, bool, error) {
	if tokenDigest, ok := token.Digest(rawToken); ok {
		row, err := db.q.GetActiveNodeTokenByDigest(ctx, store.GetActiveNodeTokenByDigestParams{
			NodeName:    normalizeName(nodeName),
			TokenDigest: sql.NullString{String: tokenDigest, Valid: true},
		})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", false, nil
			}
			return "", false, err
		}
		if !row.TokenDigest.Valid || subtle.ConstantTimeCompare([]byte(row.TokenDigest.String), []byte(tokenDigest)) != 1 {
			return "", false, nil
		}
		if shouldMarkNodeTokenUsed(row.LastUsedAt, time.Now().UTC()) {
			if err := db.q.MarkNodeTokenUsed(ctx, row.ID); err != nil {
				return "", false, err
			}
		}
		return row.NodeName, true, nil
	}

	rows, err := db.q.ListActiveNodeTokensByNodeName(ctx, normalizeName(nodeName))
	if err != nil {
		return "", false, err
	}
	checkedLegacy := 0
	for _, row := range rows {
		if row.TokenDigest.Valid {
			continue
		}
		if checkedLegacy >= legacyNodeTokenVerifyLimit {
			break
		}
		checkedLegacy++
		if token.Verify(row.TokenHash, rawToken) {
			if shouldMarkNodeTokenUsed(row.LastUsedAt, time.Now().UTC()) {
				if err := db.q.MarkNodeTokenUsed(ctx, row.ID); err != nil {
					return "", false, err
				}
			}
			return row.NodeName, true, nil
		}
	}
	return "", false, nil
}

func shouldMarkNodeTokenUsed(lastUsedAt sql.NullString, now time.Time) bool {
	if !lastUsedAt.Valid || strings.TrimSpace(lastUsedAt.String) == "" {
		return true
	}
	parsed, err := time.Parse(time.RFC3339Nano, lastUsedAt.String)
	if err != nil {
		parsed, err = time.Parse(time.RFC3339, lastUsedAt.String)
		if err != nil {
			return true
		}
	}
	return now.Sub(parsed) >= nodeTokenLastUsedUpdateInterval
}

func (db *DB) VerifyNodeToken(ctx context.Context, nodeName, rawToken string) (bool, error) {
	_, ok, err := db.AuthenticateNodeToken(ctx, nodeName, rawToken)
	return ok, err
}

func (db *DB) RevokeNodeTokens(ctx context.Context, nodeName string) error {
	node, err := db.GetNode(ctx, nodeName)
	if err != nil {
		return err
	}
	return db.q.RevokeNodeTokensByNodeID(ctx, node.ID)
}
