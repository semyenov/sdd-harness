import { type FormEvent, useState } from "react";
import { ApiError, type ControlPlaneClient } from "../api/client";
import type { MeProfile } from "../api/types";
import { IconGovernance } from "../components/Icons";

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
        <div className="row" style={{ gap: "12px" }}>
          <div className="brand-mark" style={{ width: "38px", height: "38px", fontSize: "15px" }}>
            SDD
          </div>
          <div>
            <h1 style={{ margin: 0, fontSize: "19px", lineHeight: 1.2 }}>SDD Harness</h1>
            <div className="muted">Командный портал задач, контекста OpenViking и governance</div>
          </div>
        </div>

        <div className="panel-subtle row" style={{ alignItems: "flex-start" }}>
          <IconGovernance size={16} />
          <div className="muted" style={{ flex: 1 }}>
            Токен обменивается на серверную <code className="inline-code">HttpOnly</code>-сессию с защитой{" "}
            <code className="inline-code">CSRF</code> и никогда не сохраняется в хранилище браузера.
          </div>
        </div>

        <form className="stack" onSubmit={handleSubmit}>
          <label className="field">
            <span>Токен актора (admin / member / viewer)</span>
            <input
              type="password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              placeholder="Введите токен control-plane..."
              autoComplete="off"
              disabled={busy}
            />
          </label>
          {error && <div className="alert alert-error">{error}</div>}
          <button type="submit" className="btn btn-primary" disabled={busy}>
            {busy ? "Проверка токена..." : "Войти в портал"}
          </button>
        </form>
      </div>
    </div>
  );
}
