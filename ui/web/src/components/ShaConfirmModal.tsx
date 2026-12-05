import { useState } from "react";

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

  return (
    <div className="modal-backdrop" role="dialog" aria-modal="true" aria-label={title}>
      <div className="modal-card">
        <div className="modal-header">
          <h3>{title}</h3>
          <button type="button" className="btn-ghost" onClick={onCancel} disabled={busy}>
            Закрыть
          </button>
        </div>

        <div className="modal-body">
          <div className="kv-row">
            <span className="kv-key">Объект:</span>
            <strong>{targetLabel}</strong>
          </div>
          {revision !== undefined && (
            <div className="kv-row">
              <span className="kv-key">Ревизия:</span>
              <code>#{revision}</code>
            </div>
          )}
          <div className="kv-block">
            <span className="kv-key">Ожидаемый SHA-256 (полный хеш):</span>
            <code className="sha-full">{sha256}</code>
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
