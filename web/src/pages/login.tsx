import { useState, type FormEvent } from "react";
import { LockKeyIcon } from "@phosphor-icons/react";
import { Banner, Button, SensitiveInput, Surface } from "@cloudflare/kumo";

import { adminRequestPath, readAdminResponse } from "@/admin/api";

export function LoginPage({ onAuthenticated }: { onAuthenticated: () => void }) {
  const [token, setToken] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    const trimmed = token.trim();
    if (!trimmed || submitting) return;
    setSubmitting(true);
    setError("");
    try {
      const response = await fetch(adminRequestPath("/api/admin/auth/login"), {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ token: trimmed })
      });
      await readAdminResponse<{ authenticated: boolean }>(response);
      try {
        localStorage.removeItem("boxfleet.adminToken");
      } catch {
        // Ignore storage restrictions.
      }
      setToken("");
      onAuthenticated();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Sign in failed.");
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div className="flex min-h-svh items-center justify-center bg-kumo-canvas px-4 py-12">
      <Surface className="w-full max-w-sm rounded-xl border border-kumo-hairline p-6">
        <div className="mb-5 flex items-center gap-2.5">
          <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-kumo-tint text-kumo-default ring-1 ring-kumo-hairline">
            <LockKeyIcon className="size-4" weight="duotone" />
          </span>
          <h1 className="text-base font-semibold text-kumo-default">Sign in</h1>
        </div>

        {error ? <Banner variant="error" title={error} className="mb-4" /> : null}

        <form className="flex flex-col gap-4" onSubmit={(event) => { void handleSubmit(event); }}>
          <SensitiveInput
            id="admin-login-token"
            label="Admin token"
            placeholder="Enter admin token"
            autoComplete="current-password"
            autoCorrect="off"
            autoCapitalize="none"
            spellCheck={false}
            autoFocus
            value={token}
            onChange={(event) => setToken(event.target.value)}
          />
          <Button
            type="submit"
            variant="primary"
            className="w-full justify-center"
            loading={submitting}
            disabled={!token.trim()}
          >
            Sign in
          </Button>
        </form>
      </Surface>
    </div>
  );
}
