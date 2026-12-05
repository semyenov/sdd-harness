export type ToastKind = "ok" | "warn" | "error";

export interface ToastMessage {
  id: number;
  kind: ToastKind;
  text: string;
}

interface ToastStackProps {
  toasts: ToastMessage[];
  onDismiss: (id: number) => void;
}

export function ToastStack({ toasts, onDismiss }: ToastStackProps) {
  if (toasts.length === 0) return null;
  return (
    <div className="toast-stack" role="status" aria-live="polite">
      {toasts.map((t) => (
        <div key={t.id} className={`toast toast-${t.kind}`}>
          <span className="break-anywhere">{t.text}</span>
          <button
            type="button"
            className="btn-ghost btn-sm"
            aria-label="Закрыть уведомление"
            onClick={() => onDismiss(t.id)}
          >
            x
          </button>
        </div>
      ))}
    </div>
  );
}
