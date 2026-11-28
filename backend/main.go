// DevBoard backend — a minimal Go + Gin REST API over PostgreSQL.
//
// This is the "advanced" branch's backend: the same React UI as the
// fundamentals branch, but its data now comes from real HTTP endpoints
// backed by Postgres instead of an in-memory mock store. No auth, no queues —
// just projects and tasks CRUD, plus production basics: JSON logs, Prometheus
// metrics (/metrics), liveness (/health) vs readiness (/ready) probes, and
// graceful shutdown. See observability.go.
package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var db *sql.DB

// Task mirrors the JSON shape the React UI expects.
type Task struct {
	ID          int     `json:"id"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	ProjectID   int     `json:"project_id"`
	AssigneeID  *int    `json:"assignee_id"`
	Status      string  `json:"status"`
	Priority    string  `json:"priority"`
	DueDate     *string `json:"due_date"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
}

type Project struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	OwnerID     *int   `json:"owner_id"`
	CreatedAt   string `json:"created_at"`
}

// logger is the process-wide structured logger (JSON to stdout).
var logger = newLogger()

// shuttingDown flips to true on SIGTERM so /ready fails first and Kubernetes
// stops sending new traffic before the server actually closes.
var shuttingDown atomic.Bool

func main() {
	gin.SetMode(env("GIN_MODE", gin.ReleaseMode))

	var err error
	db, err = sql.Open("postgres", buildDSN())
	if err != nil {
		fatal("open db", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	// Wait for Postgres to accept connections (compose/k8s start ordering).
	for i := 0; i < 30; i++ {
		if err = db.Ping(); err == nil {
			break
		}
		logger.Warn("waiting for postgres", "attempt", i+1, "error", err.Error())
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		fatal("ping db", err)
	}
	dbUp.Set(1)
	logger.Info("connected to postgres")

	srv := &http.Server{
		Addr:              ":" + env("PORT", "8080"),
		Handler:           newRouter(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal("http server", err)
		}
	}()

	// Graceful shutdown: on SIGTERM (pod deletion / rolling update) fail
	// readiness, give the load balancer a moment to notice, then drain.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
	<-stop
	shuttingDown.Store(true)
	logger.Info("shutdown signal received, draining")
	time.Sleep(5 * time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("graceful shutdown failed", "error", err.Error())
	}
	_ = db.Close()
	logger.Info("stopped")
}

// newRouter wires middleware and routes. Split out of main() so tests can
// exercise the HTTP layer without a real server.
func newRouter() *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery(), requestID(), observe(logger))

	// Liveness: "is the process alive?" — never touches the DB, so a DB outage
	// doesn't make Kubernetes restart healthy pods in a loop.
	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "backend"})
	})

	// Readiness: "can this pod serve traffic right now?" — checks the DB.
	r.GET("/ready", readiness)

	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	r.GET("/projects", listProjects)
	r.POST("/projects", createProject)
	r.GET("/tasks", listTasks)
	r.POST("/tasks", createTask)
	r.PATCH("/tasks/:id", updateTask)
	r.GET("/search", searchTasks)
	return r
}

func readiness(c *gin.Context) {
	if shuttingDown.Load() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "shutting_down"})
		return
	}
	if db == nil {
		dbUp.Set(0)
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "db_not_configured"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		dbUp.Set(0)
		logger.Error("readiness: db ping failed", "request_id", c.GetString("request_id"), "error", err.Error())
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "db_unreachable"})
		return
	}
	dbUp.Set(1)
	c.JSON(http.StatusOK, gin.H{"status": "ready"})
}

// buildDSN prefers an explicit POSTGRES_URL (docker-compose / local). In
// Kubernetes it assembles the URL from separate variables instead, because
// AWS-generated RDS passwords contain characters like '/', '@' and ':' that
// break a hand-concatenated URL — url.UserPassword escapes them correctly.
func buildDSN() string {
	if u := os.Getenv("POSTGRES_URL"); u != "" {
		return u
	}
	q := url.Values{}
	q.Set("sslmode", env("POSTGRES_SSLMODE", "disable")) // RDS: "require"
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(env("POSTGRES_USER", "devboard"), env("POSTGRES_PASSWORD", "devboard")),
		Host:     env("POSTGRES_HOST", "localhost") + ":" + env("POSTGRES_PORT", "5432"),
		Path:     "/" + env("POSTGRES_DB", "devboard"),
		RawQuery: q.Encode(),
	}
	return u.String()
}

func fatal(msg string, err error) {
	logger.Error(msg, "error", err.Error())
	os.Exit(1)
}

func listProjects(c *gin.Context) {
	rows, err := db.Query(
		`SELECT id, name, COALESCE(description,''), owner_id, created_at
		   FROM projects ORDER BY id`)
	if err != nil {
		fail(c, err)
		return
	}
	defer rows.Close()

	projects := []Project{}
	for rows.Next() {
		var p Project
		var created time.Time
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.OwnerID, &created); err != nil {
			fail(c, err)
			return
		}
		p.CreatedAt = created.Format(time.RFC3339)
		projects = append(projects, p)
	}
	c.JSON(http.StatusOK, gin.H{"projects": projects})
}

func createProject(c *gin.Context) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		OwnerID     *int   `json:"owner_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name is required"})
		return
	}
	var p Project
	var created time.Time
	err := db.QueryRow(
		`INSERT INTO projects (name, description, owner_id)
		 VALUES ($1, $2, $3)
		 RETURNING id, name, COALESCE(description,''), owner_id, created_at`,
		body.Name, body.Description, body.OwnerID,
	).Scan(&p.ID, &p.Name, &p.Description, &p.OwnerID, &created)
	if err != nil {
		fail(c, err)
		return
	}
	p.CreatedAt = created.Format(time.RFC3339)
	c.JSON(http.StatusCreated, p)
}

func listTasks(c *gin.Context) {
	projectID, err := strconv.Atoi(c.Query("project_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "project_id is required"})
		return
	}
	rows, err := db.Query(taskSelect+` WHERE project_id = $1 ORDER BY id`, projectID)
	if err != nil {
		fail(c, err)
		return
	}
	defer rows.Close()

	tasks, err := scanTasks(rows)
	if err != nil {
		fail(c, err)
		return
	}
	// `source` mirrors the cache/database teaching badge in the UI. There is no
	// cache layer on this branch, so it always reports "database".
	c.JSON(http.StatusOK, gin.H{"tasks": tasks, "source": "database"})
}

func createTask(c *gin.Context) {
	var body struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		ProjectID   int    `json:"project_id"`
		Status      string `json:"status"`
		Priority    string `json:"priority"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Title == "" || body.ProjectID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "title and project_id are required"})
		return
	}
	if body.Status == "" {
		body.Status = "todo"
	}
	if body.Priority == "" {
		body.Priority = "medium"
	}
	row := db.QueryRow(
		`INSERT INTO tasks (title, description, project_id, status, priority)
		 VALUES ($1, $2, $3, $4, $5)`+taskReturning,
		body.Title, body.Description, body.ProjectID, body.Status, body.Priority,
	)
	task, err := scanTask(row)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, task)
}

func updateTask(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	var patch map[string]interface{}
	if err := c.ShouldBindJSON(&patch); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}

	// Whitelist the columns a PATCH may touch — never trust raw keys in SQL.
	allowed := map[string]bool{
		"title": true, "description": true, "status": true, "priority": true,
	}
	sets := []string{}
	args := []interface{}{}
	i := 1
	for k, v := range patch {
		if !allowed[k] {
			continue
		}
		sets = append(sets, k+"=$"+strconv.Itoa(i))
		args = append(args, v)
		i++
	}
	if len(sets) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "no updatable fields"})
		return
	}
	args = append(args, id)

	query := "UPDATE tasks SET " + join(sets, ", ") +
		" WHERE id=$" + strconv.Itoa(i) + taskReturning
	row := db.QueryRow(query, args...)
	task, err := scanTask(row)
	if err == sql.ErrNoRows {
		c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, task)
}

func searchTasks(c *gin.Context) {
	q := c.Query("q")
	projectID, err := strconv.Atoi(c.Query("project_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "project_id is required"})
		return
	}
	rows, err := db.Query(
		taskSelect+` WHERE project_id = $1 AND title ILIKE '%' || $2 || '%' ORDER BY id`,
		projectID, q)
	if err != nil {
		fail(c, err)
		return
	}
	defer rows.Close()

	tasks, err := scanTasks(rows)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"results": tasks})
}

// --- shared SQL + scanning helpers ---

const taskSelect = `SELECT id, title, COALESCE(description,''), project_id, assignee_id,
	status, priority, due_date, created_at, updated_at FROM tasks`

const taskReturning = ` RETURNING id, title, COALESCE(description,''), project_id, assignee_id,
	status, priority, due_date, created_at, updated_at`

type scannable interface {
	Scan(dest ...interface{}) error
}

func scanTask(s scannable) (Task, error) {
	var t Task
	var due sql.NullTime
	var created, updated time.Time
	err := s.Scan(&t.ID, &t.Title, &t.Description, &t.ProjectID, &t.AssigneeID,
		&t.Status, &t.Priority, &due, &created, &updated)
	if err != nil {
		return t, err
	}
	if due.Valid {
		s := due.Time.Format("2006-01-02")
		t.DueDate = &s
	}
	t.CreatedAt = created.Format(time.RFC3339)
	t.UpdatedAt = updated.Format(time.RFC3339)
	return t, nil
}

func scanTasks(rows *sql.Rows) ([]Task, error) {
	tasks := []Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

func join(parts []string, sep string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}

func fail(c *gin.Context, err error) {
	logger.Error("handler error",
		"request_id", c.GetString("request_id"),
		"route", c.FullPath(),
		"error", err.Error(),
	)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
