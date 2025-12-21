package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"ReSearch/api/search"
	"ReSearch/api/site"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"
	"github.com/rs/xid"
)

var (
	QUICKWIT_URL string
	QW_INDEX     string

	REDIS_ADDR string
	REDIS_DB   int

	APIGATE_API_KEY string
	APIGATE_ENABLED bool

	redisClient *redis.Client

	httpClient = &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   5 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			MaxIdleConns:        200,
			IdleConnTimeout:     90 * time.Second,
			TLSHandshakeTimeout: 5 * time.Second,
		},
	}
)

// Job storage keys/timeouts
const (
	JobPrefix       = "quickwit:job:"
	JobTTLSeconds   = 60 * 60 // 1 hour
	BackgroundLimit = 60      // max background jobs to spawn concurrently (simple guard)
)

func main() {
	godotenv.Load("../.env")
	godotenv.Load(".env")

	QUICKWIT_URL = getEnv("QUICKWIT_ADDR", "http://127.0.0.1:7280")
	QW_INDEX = getEnv("QW_INDEX", "pages")

	REDIS_ADDR = getEnv("KVRocks_ADDR", "127.0.0.1:6379")
	REDIS_DB = mustAtoi(getEnv("KVRocks_DB", "0"))

	APIGATE_API_KEY = getEnv("APIGATE_API_KEY", "")
	APIGATE_ENABLED = getEnv("APIGATE_ENABLED", "false") == "true"

	redisClient = redis.NewClient(&redis.Options{
		Addr: REDIS_ADDR,
		DB:   REDIS_DB,
	})

	ctx := context.Background()
	if err := redisClient.Ping(ctx).Err(); err != nil {
		log.Printf("⚠️ Redis unreachable: %v", err)
	}

	search.Init(QUICKWIT_URL, QW_INDEX)

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	// r.Use(middleware.RealIP) // Removed as we are not behind a trusted proxy
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(35 * time.Second))

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		jsonOK(w, 200, map[string]string{"status": "ok"})
	})

	// Add the new search page handler
	r.Get("/search", site.SearchPage)

	r.Route("/api", func(api chi.Router) {
		api.Get("/search", SearchHandler)
		api.Post("/search", SearchHandlerPost)
		api.Post("/search/background", BackgroundSearchPost)
		api.Get("/search/job/{job_id}", BackgroundJobStatus)
	})

	addr := ":" + getEnv("PORT", "8080")
	log.Printf("🚀 API online at %s (QUICKWIT=%s INDEX=%s)", addr, QUICKWIT_URL, QW_INDEX)
	log.Fatal(http.ListenAndServe(addr, r))
}

// SearchHandler supports GET style queries where parameters are URL params.
// http://localhost:8080/api/search?q=photosynthesis&sort_by=_score&max_hits=10&start_offset=10
func SearchHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	allowed, err := isAllowed(ctx, ip)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to check allowance: "+err.Error())
		return
	}
	if !allowed {
		jsonError(w, http.StatusForbidden, "request not allowed")
		return
	}

	go logSearchRequest(ip, r.UserAgent(), r.Method, r.URL.Path)

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		q = strings.TrimSpace(r.URL.Query().Get("query"))
	}
	if q == "" {
		jsonError(w, 400, "missing q/query")
		return
	}

	req := search.SearchRequest{
		Query: q,
	}
	if v := r.URL.Query().Get("start_timestamp"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			req.StartTime = &n
		}
	}
	if v := r.URL.Query().Get("end_timestamp"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			req.EndTime = &n
		}
	}
	if v := r.URL.Query().Get("start_offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			req.StartOffset = &n
		}
	}
	if v := r.URL.Query().Get("max_hits"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			req.MaxHits = &n
		}
	}
	req.SearchField = r.URL.Query().Get("search_field")
	req.SnippetFields = r.URL.Query().Get("snippet_fields")
	req.SortBy = r.URL.Query().Get("sort_by")
	req.Format = r.URL.Query().Get("format")

	body, code, err := search.QuickwitSearch(ctx, req)
	if err != nil {
		jsonError(w, 502, "quickwit error: "+err.Error())
		return
	}
	if code != 200 {
		jsonError(w, 502, "quickwit status "+strconv.Itoa(code))
		return
	}

	// passthrough Quickwit response to client
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	w.Write(body)
}

func SearchHandlerPost(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	allowed, err := isAllowed(ctx, ip)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to check allowance: "+err.Error())
		return
	}
	if !allowed {
		jsonError(w, http.StatusForbidden, "request not allowed")
		return
	}

	go logSearchRequest(ip, r.UserAgent(), r.Method, r.URL.Path)

	var req search.SearchRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		jsonError(w, 400, "invalid json: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Query) == "" {
		jsonError(w, 400, "missing query")
		return
	}

	body, code, err := search.QuickwitSearch(ctx, req)
	if err != nil {
		jsonError(w, 502, "quickwit error: "+err.Error())
		return
	}
	if code != 200 {
		jsonError(w, 502, "quickwit status "+strconv.Itoa(code))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	w.Write(body)
}

////////////////////////////////////////////////////////////////////////////////
// BACKGROUND JOBS
////////////////////////////////////////////////////////////////////////////////

// BackgroundSearchPost accepts a JSON payload similar to SearchRequest, starts a background job,
// returns a job id immediately. Client polls /api/v1/search/job/{job_id}
func BackgroundSearchPost(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req search.SearchRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		jsonError(w, 400, "invalid json: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Query) == "" {
		jsonError(w, 400, "missing query")
		return
	}

	jobID := xid.New().String()
	key := JobPrefix + jobID

	st := map[string]interface{}{
		"status":    "queued",
		"createdAt": time.Now().Unix(),
	}
	js, _ := json.Marshal(st)
	redisClient.Set(ctx, key, js, JobTTLSeconds*time.Second)

	go func(j string, sr search.SearchRequest) {
		ctxBG, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		redisClient.Set(ctxBG, JobPrefix+j, mustJSON(map[string]interface{}{
			"status":    "running",
			"startedAt": time.Now().Unix(),
		}), JobTTLSeconds*time.Second)

		body, code, err := search.QuickwitSearch(ctxBG, sr)
		res := map[string]interface{}{
			"status": "failed",
			"error":  "",
		}
		if err != nil {
			res["error"] = err.Error()
		} else if code != 200 {
			res["error"] = fmt.Sprintf("quickwit status %d", code)
		} else {
			var parsed interface{}
			if err := json.Unmarshal(body, &parsed); err != nil {
				res["error"] = "invalid quickwit json: " + err.Error()
			} else {
				res["status"] = "done"
				res["result"] = parsed
			}
		}

		res["finishedAt"] = time.Now().Unix()
		redisClient.Set(ctxBG, JobPrefix+j, mustJSON(res), JobTTLSeconds*time.Second)
	}(jobID, req)

	jsonOK(w, 202, map[string]string{"job_id": jobID})
}

// BackgroundJobStatus returns the job state/result for a job id
func BackgroundJobStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	jobID := chi.URLParam(r, "job_id")
	if jobID == "" {
		jsonError(w, 400, "missing job_id")
		return
	}
	key := JobPrefix + jobID
	s, err := redisClient.Get(ctx, key).Result()
	if err != nil {
		if err == redis.Nil {
			jsonError(w, 404, "job not found")
		} else {
			jsonError(w, 500, "redis error: "+err.Error())
		}
		return
	}
	var parsed interface{}
	if err := json.Unmarshal([]byte(s), &parsed); err != nil {
		jsonOK(w, 200, map[string]string{"raw": s})
		return
	}
	jsonOK(w, 200, parsed)
}

////////////////////////////////////////////////////////////////////////////////
// HELPERS
////////////////////////////////////////////////////////////////////////////////

func jsonOK(w http.ResponseWriter, code int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(data)
}

func jsonError(w http.ResponseWriter, code int, msg string) {
	jsonOK(w, code, map[string]string{"error": msg})
}

func getEnv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func mustAtoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func mustJSON(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}
