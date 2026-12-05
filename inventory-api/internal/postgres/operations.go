package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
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

func operationError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	requestID := r.Header.Get("X-Request-ID")
	log.Printf("request_id=%s error_code=%s method=%s path=%q", requestID, code, r.Method, r.URL.Path)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]map[string]string{
		"error": {"code": code, "message": message, "requestId": requestID},
	})
}

func (s *Store) Idempotent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("Idempotency-Key")
		if id == "" || (r.Method != "POST" && r.Method != "PUT" && r.Method != "DELETE") || !strings.HasPrefix(r.URL.Path, "/api/inventory/") {
			next.ServeHTTP(w, r)
			return
		}
		if !operationID.MatchString(id) {
			operationError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "Некорректный идентификатор операции")
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
		if err != nil {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				operationError(w, r, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Файл слишком большой")
			} else {
				operationError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "Не удалось прочитать запрос")
			}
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
				if captured.status >= 400 {
					var failure struct {
						Error map[string]string `json:"error"`
					}
					if json.Unmarshal(raw, &failure) == nil && failure.Error != nil {
						failure.Error["requestId"] = r.Header.Get("X-Request-ID")
						return json.NewEncoder(&captured.body).Encode(failure)
					}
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
			operationError(w, r, http.StatusConflict, "CONFLICT", "Идентификатор уже использован для другой операции")
			return
		case err != nil && !errors.Is(err, errUpstreamFailure):
			operationError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "Хранилище недоступно")
			return
		}
		for key, values := range captured.headers {
			w.Header()[key] = values
		}
		w.WriteHeader(captured.status)
		_, _ = w.Write(captured.body.Bytes())
	})
}
