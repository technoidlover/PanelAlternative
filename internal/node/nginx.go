package node

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// NginxVhostSpec describes the validated parameters for an account Nginx vhost.
type NginxVhostSpec struct {
	Username      string
	Hostname      string
	Aliases       []string
	PublicHTMLDir string
	Suspended     bool
	Runtime       string
	PHPSocketPath string
	NodePort      int
}

// RenderNginxStaticVhost generates a static-only Nginx server block for a validated account.
func RenderNginxStaticVhost(username, hostname, publicHTMLDir string, suspended bool) (string, error) {
	return RenderNginxVhost(NginxVhostSpec{
		Username:      username,
		Hostname:      hostname,
		PublicHTMLDir: publicHTMLDir,
		Suspended:     suspended,
		Runtime:       RuntimeStatic,
	})
}

// RenderNginxVhost generates a platform-managed Nginx server block for static, PHP, or Node runtimes.
func RenderNginxVhost(spec NginxVhostSpec) (string, error) {
	if err := ValidateUsername(spec.Username); err != nil {
		return "", err
	}
	host, err := NormalizeAndValidateHostname(spec.Hostname)
	if err != nil {
		return "", err
	}
	aliases, err := normalizeAliases(host, spec.Aliases)
	if err != nil {
		return "", err
	}
	serverNames := strings.Join(append([]string{host}, aliases...), " ")
	runtimeID := spec.Runtime
	if runtimeID == "" {
		runtimeID = RuntimeStatic
	}

	if spec.Suspended {
		switch runtimeID {
		case RuntimeStatic, RuntimePHP, RuntimeNode, RuntimeJava, RuntimeDotnet:
		default:
			return "", fmt.Errorf("%w: %q is not a supported runtime", ErrUnsupportedRuntime, runtimeID)
		}
		return fmt.Sprintf(`# Managed by hosting-native for account %s (suspended, runtime: %s). Do not edit manually.
server {
    listen 80;
    listen [::]:80;
    server_name %s;
    add_header X-Hosting-Native-Account %s always;
    add_header X-Hosting-Native-State suspended always;
    add_header X-Hosting-Native-Runtime %s always;

    location / {
        return 503;
    }
}
`, spec.Username, runtimeID, serverNames, spec.Username, runtimeID), nil
	}

	switch runtimeID {
	case RuntimeStatic:
		docRoot, err := cleanNginxPath(spec.PublicHTMLDir, "document root")
		if err != nil {
			return "", err
		}
		return fmt.Sprintf(`# Managed by hosting-native for account %s (runtime: static). Do not edit manually.
server {
    listen 80;
    listen [::]:80;
    server_name %s;
    add_header X-Hosting-Native-Account %s always;
    add_header X-Hosting-Native-State active always;
    add_header X-Hosting-Native-Runtime static always;

    root %s;
    index index.html index.htm;

    autoindex off;
    disable_symlinks on;

    location ~ /\. {
        deny all;
        return 404;
    }

    location ~* \.(?:php[0-9]?|phtml|phar)$ {
        deny all;
        return 404;
    }

    location / {
        try_files $uri $uri/ =404;
    }
}
`, spec.Username, serverNames, spec.Username, docRoot), nil

	case RuntimePHP:
		docRoot, err := cleanNginxPath(spec.PublicHTMLDir, "document root")
		if err != nil {
			return "", err
		}
		sockPath, err := cleanNginxPath(spec.PHPSocketPath, "PHP socket")
		if err != nil {
			return "", err
		}
		return fmt.Sprintf(`# Managed by hosting-native for account %s (runtime: php). Do not edit manually.
server {
    listen 80;
    listen [::]:80;
    server_name %s;
    add_header X-Hosting-Native-Account %s always;
    add_header X-Hosting-Native-State active always;
    add_header X-Hosting-Native-Runtime php always;

    root %s;
    index index.php index.html index.htm;

    autoindex off;
    disable_symlinks on;

    location ~ /\. {
        deny all;
        return 404;
    }

    location ~ \.php$ {
        try_files $uri =404;
        include fastcgi_params;
        fastcgi_hide_header X-Hosting-Native-Account;
        fastcgi_hide_header X-Hosting-Native-State;
        fastcgi_hide_header X-Hosting-Native-Runtime;
        fastcgi_param SCRIPT_FILENAME $realpath_root$fastcgi_script_name;
        fastcgi_param DOCUMENT_ROOT $realpath_root;
        fastcgi_pass unix:%s;
    }

    location ~* \.(?:php[0-9]?|phtml|phar)$ {
        return 404;
    }

    location / {
        try_files $uri $uri/ =404;
    }
}
`, spec.Username, serverNames, spec.Username, docRoot, sockPath), nil

	case RuntimeNode, RuntimeJava, RuntimeDotnet:
		if spec.NodePort < MinNodePort || spec.NodePort > MaxNodePort {
			return "", fmt.Errorf("%w: node_port must be between %d and %d", ErrInvalidInput, MinNodePort, MaxNodePort)
		}
		return fmt.Sprintf(`# Managed by hosting-native for account %s (runtime: %s). Do not edit manually.
server {
    listen 80;
    listen [::]:80;
    server_name %s;
    add_header X-Hosting-Native-Account %s always;
    add_header X-Hosting-Native-State active always;
    add_header X-Hosting-Native-Runtime %s always;

    location / {
        proxy_pass http://127.0.0.1:%d;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_hide_header X-Hosting-Native-Account;
        proxy_hide_header X-Hosting-Native-State;
        proxy_hide_header X-Hosting-Native-Runtime;
    }
}
`, spec.Username, runtimeID, serverNames, spec.Username, runtimeID, spec.NodePort), nil

	default:
		return "", fmt.Errorf("%w: %q is not a supported runtime", ErrUnsupportedRuntime, runtimeID)
	}
}

func cleanNginxPath(raw, label string) (string, error) {
	if !isAbsPath(raw) || strings.ContainsAny(raw, "\r\n\t;{}\"'") {
		return "", fmt.Errorf("%w: invalid %s path", ErrInvalidInput, label)
	}
	return filepath.ToSlash(filepath.Clean(raw)), nil
}

// NginxManager reconciles platform-owned Nginx vhost configs with validation and rollback.
type NginxManager struct {
	Dir    string
	Runner CommandRunner
}

// ApplyVhost writes a static Nginx vhost atomically, validates with `nginx -t`,
// and reloads Nginx without stopping it. On any failure, the previous config is restored.
func (m *NginxManager) ApplyVhost(ctx context.Context, username, hostname, publicHTMLDir string, suspended bool) error {
	return m.ApplyRuntimeVhost(ctx, NginxVhostSpec{
		Username:      username,
		Hostname:      hostname,
		PublicHTMLDir: publicHTMLDir,
		Suspended:     suspended,
		Runtime:       RuntimeStatic,
	})
}

// ApplyRuntimeVhost writes the account's runtime Nginx vhost atomically, validates with `nginx -t`,
// and reloads Nginx without stopping it. On any failure, the previous config is restored.
func (m *NginxManager) ApplyRuntimeVhost(ctx context.Context, spec NginxVhostSpec) error {
	vhostPath, err := NginxVhostPath(m.Dir, spec.Username)
	if err != nil {
		return err
	}
	rendered, err := RenderNginxVhost(spec)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return fmt.Errorf("create nginx vhost directory: %w", err)
	}

	priorData, priorMode, existed, err := SnapshotFile(vhostPath)
	if err != nil {
		return err
	}

	if err := WriteFileAtomic(vhostPath, []byte(rendered), 0o644); err != nil {
		return fmt.Errorf("write nginx vhost: %w", err)
	}

	if err := m.validateAndReload(ctx); err != nil {
		if restoreErr := RestoreFile(vhostPath, priorData, priorMode, existed); restoreErr != nil {
			return fmt.Errorf("%w (additionally failed to restore prior nginx config: %v)", err, restoreErr)
		}
		return err
	}
	return nil
}

// RemoveVhost deletes the account's Nginx vhost if present, validates with `nginx -t`,
// and reloads Nginx. If validation or reload fails, the prior vhost file is restored.
func (m *NginxManager) RemoveVhost(ctx context.Context, username string) error {
	vhostPath, err := NginxVhostPath(m.Dir, username)
	if err != nil {
		return err
	}

	priorData, priorMode, existed, err := SnapshotFile(vhostPath)
	if err != nil {
		return err
	}
	if !existed {
		// A prior attempt may have removed the file before crashing ahead of reload.
		return m.validateAndReload(ctx)
	}

	if err := os.Remove(vhostPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove nginx vhost: %w", err)
	}

	if err := m.validateAndReload(ctx); err != nil {
		if restoreErr := RestoreFile(vhostPath, priorData, priorMode, true); restoreErr != nil {
			return fmt.Errorf("%w (additionally failed to restore prior nginx config: %v)", err, restoreErr)
		}
		return err
	}
	return nil
}

func (m *NginxManager) validateAndReload(ctx context.Context) error {
	out, _, err := m.Runner.Run(ctx, "nginx", "-t")
	if err != nil {
		return fmt.Errorf("nginx config validation failed: %s", sanitizeCommandOutput(out, err))
	}
	// Nginx exits successfully when it ignores a conflicting server_name.
	if strings.Contains(strings.ToLower(string(out)), "conflicting server name") {
		return fmt.Errorf("nginx server name conflicts with an existing virtual host")
	}
	if out, _, err := m.Runner.Run(ctx, "systemctl", "reload", "nginx"); err != nil {
		return fmt.Errorf("nginx reload failed: %s", sanitizeCommandOutput(out, err))
	}
	return nil
}
