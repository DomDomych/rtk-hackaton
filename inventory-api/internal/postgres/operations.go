package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

type operationTransaction struct{}

var operationID = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,80}$`)
var errOperationConflict = errors.New("operation used with different parameters")
var errUpstreamFailure = errors.New("operation failed")

type capturedResponse struct {
	headers http.Header
	status  int
	body    bytes.Buffer
}

func (r *capturedResponse) Header() http.Header { return r.headers }
func (r *capturedResponse) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}
func (r *capturedResponse) Write(p []byte) (int, error) { r.WriteHeader(200); return r.body.Write(p) }

func (s *Store) Idempotent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("Idempotency-Key")
		if id == "" || (r.Method != "POST" && r.Method != "PUT" && r.Method != "DELETE") || !strings.HasPrefix(r.URL.Path, "/api/inventory/") {
			next.ServeHTTP(w, r)
			return
		}
		if !operationID.MatchString(id) {
			http.Error(w, "Invalid operation ID", 400)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
		if err != nil {
			http.Error(w, "Request body too large", 413)
			return
		}
		digest := sha256.New()
		_, _ = io.WriteString(digest, r.Method+"\n"+r.URL.RequestURI()+"\n"+r.Header.Get("Content-Type")+"\n")
		_, _ = digest.Write(data)
		fingerprint := hex.EncodeToString(digest.Sum(nil))
		captured := capturedResponse{headers: make(http.Header)}
		err = pgx.BeginFunc(r.Context(), s.pool, func(tx pgx.Tx) error {
			ctx := r.Context()
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, id); err != nil {
				return err
			}
			var prior string
			var raw []byte
			err := tx.QueryRow(ctx, `SELECT fingerprint,status,headers,body FROM inventory_operation WHERE operation_id=$1`, id).Scan(&prior, &captured.status, &captured.headers, &raw)
			if err == nil {
				if prior != fingerprint {
					return errOperationConflict
				}
				_, _ = captured.body.Write(raw)
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			r.Body = io.NopCloser(bytes.NewReader(data))
			next.ServeHTTP(&captured, r.WithContext(context.WithValue(ctx, operationTransaction{}, tx)))
			if captured.status >= 500 {
				return errUpstreamFailure
			}
			if _, err = tx.Exec(ctx, `INSERT INTO inventory_operation(operation_id,fingerprint,status,headers,body) VALUES($1,$2,$3,$4,$5)`, id, fingerprint, captured.status, captured.headers, captured.body.Bytes()); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `DELETE FROM inventory_operation WHERE created_at<now()-interval '48 hours'`)
			return err
		})
		switch {
		case errors.Is(err, errOperationConflict):
			http.Error(w, "Operation ID already used", 409)
			return
		case err != nil && !errors.Is(err, errUpstreamFailure):
			http.Error(w, "Inventory unavailable", 503)
			return
		}
		for key, values := range captured.headers {
			w.Header()[key] = values
		}
		w.WriteHeader(captured.status)
		_, _ = w.Write(captured.body.Bytes())
	})
}
