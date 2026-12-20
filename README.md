# Kamui CLI

[![Release](https://img.shields.io/github/v/release/kamui-project/cli)](https://github.com/kamui-project/cli/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Go Report Card](https://goreportcard.com/badge/github.com/kamui-project/cli)](https://goreportcard.com/report/github.com/kamui-project/cli)

Command-line interface for [Kamui Platform](https://kamui-platform.com) - a PaaS for deploying and managing applications, databases, and cron jobs with ease.

## Features

- 🔐 **Secure Authentication** - OAuth 2.0 with GitHub SSO
- 📦 **Project Management** - List and manage your projects
- 🖥️ **Cross-Platform** - macOS, Linux, and Windows support
- 📄 **Multiple Output Formats** - Text tables or JSON for scripting

## Installation

### Homebrew (Recommended for macOS/Linux)

```bash
brew install kamui-project/tap/kamui
```

### Download Binary

Download the latest release from [GitHub Releases](https://github.com/kamui-project/cli/releases).

<details>
<summary>macOS</summary>

```bash
# Apple Silicon (M1/M2/M3)
curl -L https://github.com/kamui-project/cli/releases/latest/download/kamui_darwin_arm64.tar.gz | tar xz
sudo mv kamui /usr/local/bin/

# Intel
curl -L https://github.com/kamui-project/cli/releases/latest/download/kamui_darwin_amd64.tar.gz | tar xz
sudo mv kamui /usr/local/bin/
```

</details>

<details>
<summary>Linux</summary>

```bash
# x86_64
curl -L https://github.com/kamui-project/cli/releases/latest/download/kamui_linux_amd64.tar.gz | tar xz
sudo mv kamui /usr/local/bin/

# ARM64
curl -L https://github.com/kamui-project/cli/releases/latest/download/kamui_linux_arm64.tar.gz | tar xz
sudo mv kamui /usr/local/bin/
```

</details>

<details>
<summary>Windows</summary>

Download `kamui_windows_amd64.zip` from [GitHub Releases](https://github.com/kamui-project/cli/releases) and add to your PATH.

</details>

### Using Go

```bash
go install github.com/kamui-project/cli/cmd/kamui@latest
```

## Quick Start

### 1. Login

```bash
kamui login
```

This opens a browser window for GitHub authentication. After successful login, your credentials are stored securely.

### 2. List Projects

```bash
kamui projects list
```

Output:
```
ID                                    NAME            PLAN  REGION  APPS  DATABASES
5f809f2f-0787-40ca-9a43-a3a59edb5400  my-project      free  tokyo   2     1
21065335-ade9-4e63-bfcc-284760fa3957  another-app     pro   osaka   3     0
```

### 3. Get Project Details

```bash
kamui projects get <project-id>
```

### 4. JSON Output (for scripting)

```bash
kamui projects list -o json
```

## Commands

### Authentication

| Command | Description |
|---------|-------------|
| `kamui login` | Authenticate with Kamui Platform via GitHub |
| `kamui logout` | Clear stored credentials |

### Projects

| Command | Description |
|---------|-------------|
| `kamui projects list` | List all projects |
| `kamui projects get <id>` | Get project details by ID |
| `kamui projects create` | Create a new project |
| `kamui projects delete <id>` | Delete a project |

### Apps

| Command | Description |
|---------|-------------|
| `kamui apps list -p <project>` | List all apps in a project |
| `kamui apps create` | Create a new app (dynamic or static) |
| `kamui apps delete <id>` | Delete an app |

For GitHub web server apps, new environment variables are runtime-only by default.
Pair `--env SITE_LANGUAGE=ja` with `--build-env SITE_LANGUAGE=true` during creation to make that key available to setup and build code.
Run `kamui apps build-env APP_ID` to list key names and build access.
Use `kamui apps build-env APP_ID --set SITE_LANGUAGE=false` to change access and redeploy. Stored values remain available at runtime.

The `apps create` command supports two app types:
- **Dynamic app** - Server-side applications (Node.js, Go, Python)
- **Static app (GitHub)** - Static sites from GitHub repository

### Global Flags

| Flag | Description |
|------|-------------|
| `-o, --output` | Output format: `text` (default) or `json` |
| `-h, --help` | Show help for any command |
| `-v, --version` | Show version information |

## Configuration

Credentials are stored in `~/.kamui/config.json`. This file contains your OAuth tokens and should be kept secure.

```bash
# View config location
ls ~/.kamui/
```

## Development

### Prerequisites

- Go 1.21 or later

### Building from Source

```bash
git clone https://github.com/kamui-project/cli.git
cd cli
go build -o kamui ./cmd/kamui
```

### Running Tests

```bash
go test -v ./...
```

### Project Structure

```
cli/
├── cmd/kamui/              # Entry point
├── internal/
│   ├── api/                # HTTP client for Kamui API
│   ├── auth/               # OAuth 2.0 authentication flow
│   ├── cmd/                # CLI commands (interface layer)
│   ├── config/             # Configuration management
│   ├── di/                 # Dependency injection container
│   └── service/
│       ├── interface/      # Service interfaces
│       ├── auth.go         # Auth service implementation
│       └── project.go      # Project service implementation
├── .goreleaser.yaml        # Release configuration
└── go.mod
```

### Architecture

The CLI follows a clean architecture pattern:

- **Interface Layer** (`internal/cmd/`) - Cobra commands, user interaction
- **Service Layer** (`internal/service/`) - Business logic, API orchestration
- **API Layer** (`internal/api/`) - HTTP client for backend communication

Services are injected via a DI container, making the code testable with mocks.

## Contributing

Contributions are welcome! Please feel free to submit a Pull Request.

1. Fork the repository
2. Create your feature branch (`git checkout -b feature/amazing-feature`)
3. Commit your changes (`git commit -m 'Add amazing feature'`)
4. Push to the branch (`git push origin feature/amazing-feature`)
5. Open a Pull Request

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.

## Links

- [Kamui Platform](https://kamui-platform.com)
- [Documentation](https://docs.kamui-platform.com)
- [GitHub Issues](https://github.com/kamui-project/cli/issues)


## Database connections

Once external access is enabled, these commands use short-lived access
permits and verified TLS:

```sh
kamui db connect myproject/mydb
kamui db daemon start
kamui db daemon status
kamui db daemon stop
```

`connect` runs psql. The daemon listens on a fixed loopback port per
database. Start it again after enabling a new database or changing the
database CA. Restarting disconnects existing daemon sessions. Use
`kamui db daemon status` to find the port and TLS settings for each database.

Permits renew while a SQL connection is open, without recreating that connection.
If renewal is rejected or unavailable, the connection closes at its current permit
expiry. Failed SQL/transactions are not automatically replayed. The API and proxy
must support this protocol; the CLI does not fall back to the shared access token.
The legacy JSON field `cloudflared_pid` now identifies the listener's daemon process.

To keep development credentials and daemon state separate, set `KAMUI_CONFIG_DIR`
to an absolute directory before login and before every CLI/daemon command. The
default remains `~/.kamui`. Use separate directories for different API environments;
configure `api_url` in that directory's `config.json` before logging in.

TLS, permit renewal, daemon and PostgreSQL connectivity have been verified
against the development environment.

### Local database TLS

`kamui db connect` configures psql with `sslmode=verify-full`. For managed
CloudNativePG databases, psql verifies the database name and CA from the
access permit over a dedicated loopback tunnel. TLS runs directly to PostgreSQL
so SCRAM channel binding sees the database certificate. This path does not
reuse the daemon. PgCat connections continue to use the local CA.

For **CNPG (EBS)**, the daemon also forwards TLS directly to PostgreSQL.
Use the port, `host` and `sslrootcert` shown for that database by
`kamui db daemon status` (JSON fields `local_port`, `tls_server_name` and
`tls_ca_file`). The client must verify the database hostname while connecting
to the loopback address. For example, with libpq:

```sh
psql "host=<TLS host> hostaddr=127.0.0.1 port=<port> dbname=app user=app_external sslmode=verify-full sslrootcert='<CA path>' channel_binding=require"
```

Enter the external password when prompted. GUI clients need separate settings
for the TLS name and network address, or local name resolution that maps that
exact hostname to 127.0.0.1. The CLI does not edit DNS or hosts files.
If the client cannot do this, use `kamui db connect` instead.

For **PgCat (Aurora)**, keep host `127.0.0.1`, the port shown by
`kamui db daemon status`, and **verify-full** with the local CA printed by
`kamui db daemon start` (normally `~/.kamui/db-local-ca.pem`). The daemon
verifies a second TLS connection to PgCat.

The config directory must be private (mode 0700); identity and CA files use
0600. Never share `db-local-identity.pem`, which contains the private key.
The local identity is separate from login tokens and the tenant's upstream CA.
A stale PID/port cannot authenticate with the pinned certificate; connection
fails before DB credentials are transmitted. The two-year local certificate
is not silently rotated: renew it deliberately and update GUI trust settings
before it expires. Processes with access to the same OS account's private files
remain outside this protection boundary.

On Windows, local TLS paths are checked using their owner and DACL instead of Unix mode bits. Only the current account, LocalSystem and Administrators may have access. Restrict an existing custom config directory ACL before using it if the CLI rejects it. PostgreSQL cancellation uses its fixed CancelRequest packet; ordinary plaintext startup packets remain rejected.
