package runtime

import "testing"

func TestMayHoldSecrets(t *testing.T) {
	for _, name := range []string{".env", "a b/.env.local", ".env.example", "prod.env", ".envrc", "deploy/server.PEM", "id_ed25519", "id_rsa.old", "server.key.bak", "x.pem.1", ".netrc~",
		"config/secrets.yaml", ".npmrc", ".git-credentials", ".docker/config.json", "home/.aws/config", ".kube/config", "kubeconfig", ".htpasswd", "a.tfstate", "prod.tfvars", "k.jks",
		"service-account-1.json", "auth.json", ".cargo/credentials.toml", "db-password.txt", "client_secret_123.json", "secrets/anything.go", ".ssh/known", "odd\n.pem", "Passwords"} {
		if !MayHoldSecrets(name) {
			t.Errorf("%q may not", name)
		}
	}
	for _, name := range []string{"env.go", "secrets.go", "password_reset.tsx", "keyboard.txt", "environment.md", "tokens.json", "main.go", "secretary.txt", "config.json", "", "/"} {
		if MayHoldSecrets(name) {
			t.Errorf("%q may", name)
		}
	}
}
