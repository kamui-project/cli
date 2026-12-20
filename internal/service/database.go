package service

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/kamui-project/kamui-cli/internal/api"
	"github.com/kamui-project/kamui-cli/internal/clientinfo"
	"github.com/kamui-project/kamui-cli/internal/config"
	"github.com/kamui-project/kamui-cli/internal/daemon"
	"github.com/kamui-project/kamui-cli/internal/dbaccess"
	"github.com/kamui-project/kamui-cli/internal/localtls"
	"github.com/kamui-project/kamui-cli/internal/portcalc"
	iface "github.com/kamui-project/kamui-cli/internal/service/interface"
)

// databaseService implements iface.DatabaseService.
type databaseService struct {
	configManager  *config.Manager
	authService    iface.AuthService
	projectService iface.ProjectService
}

// NewDatabaseService wires the dependencies.
func NewDatabaseService(configManager *config.Manager, authService iface.AuthService, projectService iface.ProjectService) iface.DatabaseService {
	return &databaseService{
		configManager:  configManager,
		authService:    authService,
		projectService: projectService,
	}
}

func (s *databaseService) getAPIClient(ctx context.Context) (*api.Client, error) {
	if err := s.authService.EnsureAuthenticated(ctx); err != nil {
		return nil, err
	}
	token, err := s.configManager.GetAccessToken()
	if err != nil {
		return nil, fmt.Errorf("failed to get access token: %w", err)
	}
	apiURL, err := s.configManager.GetAPIURL()
	if err != nil {
		return nil, fmt.Errorf("failed to get API URL: %w", err)
	}
	return api.NewClient(apiURL, token), nil
}

// Connect implements `kamui db connect <project>/<db>`.
func (s *databaseService) Connect(ctx context.Context, projectAndDB string) error {
	projectName, dbName, err := parseProjectDB(projectAndDB)
	if err != nil {
		return err
	}

	// 1. Resolve project + database via API.
	project, db, err := s.resolveProjectAndDB(ctx, projectName, dbName)
	if err != nil {
		return err
	}

	// 2. Fetch external-connection (decrypted password).
	client, err := s.getAPIClient(ctx)
	if err != nil {
		return err
	}
	conn, err := client.GetDatabaseExternalConnection(ctx, db.ID)
	if err != nil {
		var apiErr *api.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == 409 {
			return fmt.Errorf(
				"this database has no external password yet — please open the dashboard, " +
					"go to the database detail page, and click \"Regenerate password\" once to initialize")
		}
		return fmt.Errorf("failed to get external connection info: %w", err)
	}

	provider := NewDatabasePermitProvider(s.configManager, s.authService, db.ID)
	target, err := provider(ctx)
	if err != nil {
		return fmt.Errorf("database access unavailable: %w", err)
	}
	host := "127.0.0.1"
	var caFile string
	var port int
	var localTLS *tls.Config
	directTLS := usesDatabaseTLS(target, project.ID, db.ID)
	if directTLS {
		// A split TLS session presents the wrong certificate to SCRAM-PLUS.
		// Use a dedicated listener even when a local daemon is running.
		dir, err := os.MkdirTemp("", "kamui-db-ca-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		host = target.TLSServerName
		caFile = filepath.Join(dir, "ca.pem")
		if err := os.WriteFile(caFile, []byte(target.TLSCACert), 0600); err != nil {
			return err
		}
	} else {
		identity, err := localtls.LoadOrCreate(ctx)
		if err != nil {
			return err
		}
		caFile = identity.CertificateFile
		if entry := findDaemonEntryForDB(db.ID); entry != nil && daemon.IsAlive(entry.CloudflaredPID) {
			port = entry.LocalPort
		}
		localTLS = identity.ServerConfig
	}
	if port == 0 {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		port = listener.Addr().(*net.TCPAddr).Port
		tunnelCtx, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() {
			report := func(err error) { fmt.Fprintln(os.Stderr, err) }
			if directTLS {
				done <- dbaccess.ServeDirectTLS(tunnelCtx, listener, provider, target.Target(), report)
			} else {
				done <- dbaccess.Serve(tunnelCtx, listener, provider, localTLS, report)
			}
		}()
		defer func() { cancel(); listener.Close(); <-done }()
	}
	// psql receives terminal SIGINT itself. SIGTERM cancels the connection.
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM)
	defer stop()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT)
	defer signal.Stop(sigCh)

	psql, err := exec.LookPath("psql")
	if err != nil {
		return fmt.Errorf("psql not found on PATH. Install PostgreSQL client tools first " +
			"(macOS: `brew install libpq && brew link --force libpq`, Linux: `apt install postgresql-client`)")
	}
	psqlCmd := exec.CommandContext(ctx, psql,
		"-h", host,
		"-p", fmt.Sprintf("%d", port),
		"-U", conn.User,
		"-d", "dbname="+quoteLibpqParameter(conn.Database)+" hostaddr=127.0.0.1 sslmode=verify-full sslrootcert="+quoteLibpqParameter(caFile)+" gssencmode=disable",
	)
	psqlCmd.Stdin = os.Stdin
	psqlCmd.Stdout = os.Stdout
	psqlCmd.Stderr = os.Stderr
	psqlCmd.Env = append(os.Environ(), "PGPASSWORD="+conn.Password, "PGSSLMODE=verify-full", "PGSSLROOTCERT="+caFile, "PGGSSENCMODE=disable")

	fmt.Fprintf(os.Stderr, "Opening %s/%s as %s. Type \\q to exit.\n", project.Name, db.Name, conn.User)
	return psqlCmd.Run()
}

// NewDatabasePermitProvider rechecks authorization on each connection and renewal.
// It never stores permits or database passwords in daemon state.
func NewDatabasePermitProvider(manager *config.Manager, auth iface.AuthService, databaseID string) dbaccess.Provider {
	return func(ctx context.Context) (*dbaccess.Permit, error) {
		s := &databaseService{configManager: manager, authService: auth}
		client, err := s.getAPIClient(ctx)
		if err != nil {
			return nil, err
		}
		return client.GetDatabaseAccessPermit(ctx, databaseID)
	}
}

// DaemonStart implements `kamui db daemon start`.
func (s *databaseService) DaemonStart(ctx context.Context) error {
	// 1. Reject if a daemon is already running.
	if pid, _ := daemon.ReadPID(); pid > 0 && daemon.IsAlive(pid) {
		return fmt.Errorf("kamui db daemon is already running (pid %d). Use `kamui db daemon stop` first", pid)
	}
	// Stale PID file? Clean it up.
	_ = daemon.RemovePID()
	_ = daemon.RemoveState()

	// 2. Build the list of tunnels to spawn.
	tunnels, err := s.collectTunnels(ctx)
	if err != nil {
		return err
	}
	if len(tunnels) == 0 {
		return fmt.Errorf("no Pro databases with external-connection set up. Create a database or " +
			"press \"Regenerate password\" in the dashboard to initialize one, then try again")
	}

	// Re-exec the CLI; the daemon obtains permits with the existing login.
	tunnelsJSON, err := json.Marshal(tunnels)
	if err != nil {
		return err
	}
	pid, err := daemon.LaunchDetached(string(tunnelsJSON))
	if err != nil {
		return err
	}
	// The child writes PID and state only after every listener is bound.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st, _ := daemon.ReadState(); st != nil && st.DaemonPID == pid && st.Transport == daemon.Transport && len(st.Entries) == len(tunnels) {
			fmt.Fprintf(os.Stderr, "✓ kamui db daemon started (pid %d). Run `kamui db daemon status` to see ports.\n", pid)
			var directTLS, localTLS bool
			for _, entry := range st.Entries {
				if entry.TLSServerName != "" {
					directTLS = true
				} else {
					localTLS = true
				}
			}
			if localTLS {
				identity, err := localtls.LoadOrCreate(ctx)
				if err != nil {
					return err
				}
				fmt.Fprintf(os.Stderr, "For connections using host 127.0.0.1, use verify-full with CA file %s\n", identity.CertificateFile)
			}
			if directTLS {
				fmt.Fprintln(os.Stderr, "For connections with a TLS hostname, use verify-full with the host and CA file shown by kamui db daemon status.")
			}
			return nil
		}
		if !daemon.IsAlive(pid) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = daemon.SignalAndWaitStop(pid, time.Second)
	return fmt.Errorf("database daemon did not start; check db-daemon.log in the configuration directory")
}

// DaemonStatus implements `kamui db daemon status`.
func (s *databaseService) DaemonStatus(_ context.Context) ([]iface.DaemonEntry, error) {
	st, err := daemon.ReadState()
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, nil
	}
	out := make([]iface.DaemonEntry, 0, len(st.Entries))
	for _, e := range st.Entries {
		out = append(out, iface.DaemonEntry{
			ProjectName:    e.ProjectName,
			DatabaseName:   e.DatabaseName,
			DatabaseID:     e.DatabaseID,
			LocalPort:      e.LocalPort,
			TLSServerName:  e.TLSServerName,
			TLSCAFile:      e.TLSCAFile,
			CloudflaredPID: e.CloudflaredPID,
			Alive:          daemon.IsAlive(e.CloudflaredPID),
		})
	}
	return out, nil
}

// DaemonStop implements `kamui db daemon stop`.
func (s *databaseService) DaemonStop(_ context.Context) error {
	pid, err := daemon.ReadPID()
	if err != nil {
		return err
	}
	if pid == 0 {
		return fmt.Errorf("kamui db daemon is not running")
	}
	if err := daemon.SignalAndWaitStop(pid, 10*time.Second); err != nil {
		return err
	}
	_ = daemon.RemovePID()
	_ = daemon.RemoveState()
	fmt.Fprintf(os.Stderr, "✓ kamui db daemon stopped (was pid %d).\n", pid)
	return nil
}

func usesDatabaseTLS(p *dbaccess.Permit, projectID, databaseID string) bool {
	return p.TLSServerName == "pg-"+databaseID+"-rw."+projectID+".svc"
}

// collectTunnels uses the permit API to find authorized databases without
// fetching their passwords. Unavailable or unauthorized databases are skipped.
func (s *databaseService) collectTunnels(ctx context.Context) ([]daemon.Tunnel, error) {
	projects, err := s.projectService.ListProjects(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list projects: %w", err)
	}
	apiCli, err := s.getAPIClient(ctx)
	if err != nil {
		return nil, err
	}
	var out []daemon.Tunnel
	for _, p := range projects {
		// /api/projects (list) doesn't include databases; need /api/projects/{id}
		full, err := s.projectService.GetProject(ctx, p.ID)
		if err != nil {
			if errors.Is(err, clientinfo.ErrUpdateRequired) {
				return nil, err
			}
			fmt.Fprintf(os.Stderr, "warning: failed to read project %s: %v\n", p.Name, err)
			continue
		}
		for _, db := range full.Databases {
			permit, err := apiCli.GetDatabaseAccessPermit(ctx, db.ID)
			if err != nil {
				if errors.Is(err, clientinfo.ErrUpdateRequired) {
					return nil, err
				}
				var apiErr *api.APIError
				if errors.As(err, &apiErr) && (apiErr.StatusCode == 404 || apiErr.StatusCode == 409 || apiErr.StatusCode == 400) {
					// External connection not initialized, or non-Pro plan — skip silently.
					continue
				}
				if errors.As(err, &apiErr) && apiErr.StatusCode == 403 {
					// Not the owner — skip silently.
					continue
				}
				fmt.Fprintf(os.Stderr, "warning: %s/%s skipped: %v\n", p.Name, db.Name, err)
				continue
			}
			tunnel := daemon.Tunnel{
				ProjectName:  p.Name,
				DatabaseName: db.Name,
				DatabaseID:   db.ID,
				LocalPort:    portcalc.Port(db.ID),
				RemoteHost:   permit.Endpoint,
			}
			if usesDatabaseTLS(permit, p.ID, db.ID) {
				target := permit.Target()
				tunnel.DirectTLS = &target
			} else if strings.HasPrefix(permit.TLSServerName, "pg-") {
				return nil, errors.New("managed database TLS name does not match project and database")
			}
			out = append(out, tunnel)
		}
	}
	return out, nil
}

// resolveProjectAndDB looks up a project by name and a database by name within
// it. Used by `kamui db connect`.
func (s *databaseService) resolveProjectAndDB(ctx context.Context, projectName, dbName string) (*iface.Project, *iface.Database, error) {
	projects, err := s.projectService.ListProjects(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list projects: %w", err)
	}
	var project *iface.Project
	for i := range projects {
		if projects[i].Name == projectName {
			p := projects[i]
			project = &p
			break
		}
	}
	if project == nil {
		return nil, nil, fmt.Errorf("project %q not found (or you don't have access)", projectName)
	}
	full, err := s.projectService.GetProject(ctx, project.ID)
	if err != nil {
		return nil, nil, err
	}
	for i := range full.Databases {
		if full.Databases[i].Name == dbName {
			return full, &full.Databases[i], nil
		}
	}
	return nil, nil, fmt.Errorf("database %q not found in project %q", dbName, projectName)
}

// parseProjectDB splits "project/db" into its components.
func parseProjectDB(s string) (project, db string, err error) {
	parts := strings.SplitN(s, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("argument must be <project>/<db>, got %q", s)
	}
	return parts[0], parts[1], nil
}

// findDaemonEntryForDB returns the daemon's tunnel entry for this DB, or nil
// if the daemon is not running or doesn't tunnel it.
func findDaemonEntryForDB(dbID string) *daemon.Entry {
	st, err := daemon.ReadState()
	if err != nil || st == nil || st.Transport != daemon.Transport || !daemon.IsAlive(st.DaemonPID) {
		return nil
	}
	for i := range st.Entries {
		if st.Entries[i].DatabaseID == dbID {
			return &st.Entries[i]
		}
	}
	return nil
}

// libpq service entries override environment defaults, so pin TLS options in
// the connection string. Escape keyword values independently of shell syntax.
func quoteLibpqParameter(value string) string {
	return "'" + strings.NewReplacer("\\", "\\\\", "'", "\\'").Replace(value) + "'"
}
