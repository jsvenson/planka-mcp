// Command planka-mcp is an MCP server for Planka v2 boards.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // lets TZ work in images without zoneinfo

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/sierikov/planka-mcp/internal/planka"
	"github.com/sierikov/planka-mcp/internal/service"
	"github.com/sierikov/planka-mcp/internal/tools"
	"github.com/sierikov/planka-mcp/internal/unsplash"
)

// usage is what `planka-mcp help` and -h print.
const usage = `planka-mcp: an MCP server for Planka v2 kanban boards.

Usage:
  planka-mcp [flags]   serve MCP, over stdio unless -transport http
  planka-mcp setup     sign in to Planka, save the settings and add this server
                       to your AI agents (planka-mcp setup -h lists its flags)
  planka-mcp version   print the version
  planka-mcp help      print this help

Flags (each overrides its environment variable):
  -url URL             base URL of your Planka (PLANKA_URL), e.g. https://planka.example.com
  -transport MODE      stdio (default) or http (PLANKA_MCP_TRANSPORT)
  -addr ADDRESS        listen address in http mode (PLANKA_MCP_ADDR, default :8080)

PLANKA_PUBLIC_URL is the address people open Planka at, for card links in
results, when it differs from PLANKA_URL (default: PLANKA_URL).
UNSPLASH_ACCESS_KEY lets search_backgrounds show Unsplash photos for some words
and set_project_background take unsplash.com photo page links; image links
and gradients work without it.

Credentials, stdio mode only:
  PLANKA_API_KEY                     your Planka API key
  PLANKA_USERNAME, PLANKA_PASSWORD   log in instead, for users without an API key
What neither these variables nor the flags set comes from the settings file
that planka-mcp setup saves, as long as its URL is the one in use (planka-mcp
setup -h shows where it is).
In http mode each client sends its own key as "Authorization: Bearer <key>",
and the settings file is not read.

Docs: https://github.com/sierikov/planka-mcp
`

func main() {
	if args := os.Args[1:]; len(args) > 0 && args[0] == "setup" {
		os.Exit(runSetup(context.Background(), args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	if code, ok := command(os.Args[1:], os.Stdout); ok {
		os.Exit(code)
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(logger)

	cfg, err := loadConfig(os.Args[1:], os.Getenv, savedSettings)
	if errors.Is(err, flag.ErrHelp) {
		_, _ = fmt.Fprint(os.Stdout, usage)
		return
	}
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(2)
	}
	if cfg.APIKeyIgnored {
		logger.Warn("PLANKA_USERNAME and PLANKA_PASSWORD are set, so PLANKA_API_KEY is ignored")
	}
	if msg := cfg.plainHTTPWarning(); msg != "" {
		logger.Warn("insecure PLANKA_URL", "detail", msg) // gosec G706 wants a constant message
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err = run(ctx, cfg, os.Stdin, os.Stdout)
	stop()
	if err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("planka-mcp stopped", "error", err)
		os.Exit(1)
	}
}

// command runs the commands that are not the server: help and version. It
// reports whether args named one, and the exit code.
func command(args []string, stdout io.Writer) (code int, ok bool) {
	if len(args) != 1 {
		return 0, false
	}
	switch args[0] {
	case "help", "-h", "-help", "--help":
		_, _ = fmt.Fprint(stdout, usage)
	case "version", "-version", "--version":
		version := buildVersion()
		_, _ = fmt.Fprintln(stdout, version)
		if checker, ok := newChecker(version, os.Getenv); ok {
			reportUpdate(context.Background(), stdout, checker)
		}
	default:
		return 0, false
	}
	return 0, true
}

// newDeps wires the services on a Planka client. publicURL is the base of the
// card links in tool results. uploads lets add_attachment read local files,
// which only stdio mode does: there the server runs on the user's machine.
// photos fetches project backgrounds from Unsplash.
func newDeps(c *planka.Client, publicURL string, uploads bool, photos *unsplash.Client) tools.Deps {
	catalog := service.NewCatalog(c, c)
	cards := service.NewCards(catalog, c)
	return tools.Deps{
		Catalog:      catalog,
		Cards:        cards,
		Comments:     service.NewComments(cards, c),
		Tasks:        service.NewTasks(cards, c),
		Lists:        service.NewLists(cards, c),
		Attachments:  service.NewAttachments(cards, c, uploads),
		Labels:       service.NewLabels(cards, c),
		CustomFields: service.NewCustomFields(cards, c),
		FieldGroups:  service.NewFieldGroups(cards, c),
		Boards:       service.NewBoards(cards, c, c),
		Projects:     service.NewProjects(cards, c, photos),

		PublicURL:   publicURL,
		Uploads:     uploads,
		PhotoSearch: photos.CanSearch(),
	}
}

// run serves MCP as cfg says until ctx ends. In stdio mode the protocol runs on stdin and stdout.
func run(ctx context.Context, cfg Config, stdin io.Reader, stdout io.Writer) error {
	switch cfg.Transport {
	case transportStdio:
		client := planka.NewClient(cfg.URL, stdioAuth(cfg))
		defer logout(ctx, client)
		deps := newDeps(client, cfg.PublicURL, true, unsplash.New(cfg.UnsplashKey))
		if checker, ok := newChecker(buildVersion(), os.Getenv); ok {
			deps.Notice = updateInstructions(checker)
			// For the next start: the notice above came from the cache.
			go func() { _ = checker.Refresh(ctx) }()
		}
		server := tools.NewServer(deps, buildVersion())
		// The SDK closes the reader when ctx ends, which is what unblocks a read on an idle
		// stdin, so a closable reader must keep its Close. Stdout is never closed.
		reader, ok := stdin.(io.ReadCloser)
		if !ok {
			reader = io.NopCloser(stdin)
		}
		transport := &mcp.IOTransport{
			Reader: reader,
			Writer: nopWriteCloser{stdout},
		}
		return server.Run(ctx, transport)
	case transportHTTP:
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Addr)
		if err != nil {
			return fmt.Errorf("listen on %s: %w", cfg.Addr, err)
		}
		return runHTTP(ctx, cfg, ln)
	default:
		return fmt.Errorf("unknown transport %q", cfg.Transport)
	}
}

// stdioAuth is how the stdio client authenticates: the login when one is set, else the API key.
func stdioAuth(cfg Config) planka.Option {
	if cfg.Username != "" {
		return planka.WithLogin(cfg.Username, cfg.Password)
	}
	return planka.WithStaticKey(cfg.APIKey)
}

// logoutTimeout bounds the logout on shutdown, so a Planka that stopped answering cannot hold
// the process open.
const logoutTimeout = 3 * time.Second

// logout ends the client's login session, if it has one, when the server stops. It runs after
// ctx has ended, so it uses its own deadline.
func logout(ctx context.Context, client *planka.Client) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), logoutTimeout)
	defer cancel()
	if err := client.Logout(ctx); err != nil {
		slog.Default().Warn("could not log out of Planka", "error", err)
	}
}

// runHTTP serves MCP over HTTP on ln until ctx ends. One client without a static key serves
// every request: each carries its own key in its context.
func runHTTP(ctx context.Context, cfg Config, ln net.Listener) error {
	client := planka.NewClient(cfg.URL, planka.WithRemoteCallers())
	server := tools.NewServer(newDeps(client, cfg.PublicURL, false, unsplash.New(cfg.UnsplashKey)), buildVersion())
	logger := slog.Default() // main installs its stderr logger as the default
	return serveHTTP(ctx, ln, newHTTPHandler(server, logger), logger)
}

// nopWriteCloser leaves the underlying writer open: the process owns stdout.
type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }
