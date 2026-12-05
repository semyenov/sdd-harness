import { useEffect, useState } from "react";
import { CopyButton } from "./CopyButton";

export interface ShaConfirmModalProps {
  title: string;
  targetLabel: string;
  sha256: string;
  revision?: number;
  confirmLabel: string;
  danger?: boolean;
  requireReason?: boolean;
  busy?: boolean;
  error?: string | null;
  onConfirm: (reason: string) => void;
  onCancel: () => void;
}

export function ShaConfirmModal({
  title,
  targetLabel,
  sha256,
  revision,
  confirmLabel,
  danger,
  requireReason,
  busy,
  error,
  onConfirm,
  onCancel,
}: ShaConfirmModalProps) {
  const [reason, setReason] = useState("");
  const [checked, setChecked] = useState(false);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) {
        e.preventDefault();
        onCancel();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [busy, onCancel]);

  return (
    <div
      className="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label={title}
      onClick={() => {
        if (!busy) onCancel();
      }}
    >
      <div className="modal-card" onClick={(e) => e.stopPropagation()}>
        <div className="modal-header">
          <h3>{title}</h3>
          <button type="button" autoFocus className="btn-ghost" onClick={onCancel} disabled={busy}>
            Закрыть
          </button>
        </div>

        <div className="modal-body">
          <div className="kv-row">
            <span className="kv-key">Объект:</span>
            <strong className="break-anywhere">{targetLabel}</strong>
          </div>
          {revision !== undefined && (
            <div className="kv-row">
              <span className="kv-key">Ревизия:</span>
              <code className="inline-code">#{revision}</code>
            </div>
          )}
          <div className="kv-block">
            <span className="kv-key">Ожидаемый SHA-256 (полный хеш):</span>
            <div className="sha-box">
              <code className="sha-full">{sha256}</code>
              <CopyButton value={sha256} title="Копировать SHA-256" />
            </div>
          </div>

          {requireReason && (
            <label className="field">
              <span>Причина отклонения (необязательно)</span>
              <textarea
                rows={3}
                value={reason}
                onChange={(e) => setReason(e.target.value)}
                placeholder="Укажите причину отклонения для автора предложения..."
                disabled={busy}
              />
            </label>
          )}

          <label className="checkbox-row">
            <input
              type="checkbox"
              checked={checked}
              onChange={(e) => setChecked(e.target.checked)}
              disabled={busy}
            />
            <span>Подтверждаю сверку ревизии и полного SHA-256 содержимого</span>
          </label>

          {error && <div className="alert alert-error">{error}</div>}
        </div>

        <div className="modal-footer">
          <button type="button" className="btn" onClick={onCancel} disabled={busy}>
            Отмена
          </button>
          <button
            type="button"
            className={danger ? "btn btn-danger" : "btn btn-primary"}
            disabled={!checked || busy}
            onClick={() => onConfirm(reason.trim())}
          >
            {busy ? "Выполняется..." : confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}
