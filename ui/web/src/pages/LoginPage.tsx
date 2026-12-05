import { type FormEvent, useState } from "react";
import { ApiError, type ControlPlaneClient } from "../api/client";
import type { MeProfile } from "../api/types";

interface LoginPageProps {
  client: ControlPlaneClient;
  onAuthenticated: (profile: MeProfile) => void;
}

export function LoginPage({ client, onAuthenticated }: LoginPageProps) {
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = token.trim();
    if (!trimmed) {
      setError("Введите токен доступа control-plane");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const sess = await client.login(trimmed);
      setToken("");
      onAuthenticated({
        id: sess.actor.id,
        name: sess.actor.name,
        role: sess.actor.role,
        auth_mode: "cookie",
        csrf_token: sess.csrf_token,
      });
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setError("Неверный или неактивный токен доступа");
      } else {
        setError(err instanceof Error ? err.message : "Не удалось выполнить вход");
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="login-wrapper">
      <div className="login-card stack">
        <div>
          <h1 style={{ margin: "0 0 6px", fontSize: "20px" }}>SDD Harness -- Командный портал</h1>
          <p className="muted" style={{ margin: 0 }}>
            Вход по токену <code>control-plane</code>. Токен обменивается на серверную <code>HttpOnly</code>-сессию и не сохраняется в хранилище браузера.
          </p>
        </div>

        <form className="stack" onSubmit={handleSubmit}>
          <label className="field">
            <span>Токен актора (admin / member / viewer)</span>
            <input
              type="password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              placeholder="sdd-..."
              autoComplete="off"
              disabled={busy}
            />
          </label>
          {error && <div className="alert alert-error">{error}</div>}
          <button type="submit" className="btn btn-primary" disabled={busy}>
            {busy ? "Проверка токена..." : "Войти"}
          </button>
        </form>
      </div>
    </div>
  );
}
