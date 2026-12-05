import { useEffect, useMemo, useState } from "react";
import { IconSearch } from "./Icons";

export interface PaletteCommand {
  id: string;
  group: string;
  title: string;
  subtitle?: string;
  keywords?: string;
  action: () => void;
}

export function filterPaletteCommands(commands: PaletteCommand[], rawQuery: string, limit = 14): PaletteCommand[] {
  const q = rawQuery.trim().toLowerCase();
  if (!q) return commands.slice(0, limit);
  return commands
    .filter((c) => {
      const hay = `${c.group} ${c.title} ${c.subtitle ?? ""} ${c.keywords ?? ""}`.toLowerCase();
      return hay.includes(q);
    })
    .slice(0, limit);
}

interface CommandPaletteProps {
  open: boolean;
  commands: PaletteCommand[];
  onClose: () => void;
}

export function CommandPalette({ open, commands, onClose }: CommandPaletteProps) {
  const [query, setQuery] = useState("");
  const [activeIdx, setActiveIdx] = useState(0);

  const filtered = useMemo(() => filterPaletteCommands(commands, query, 14), [commands, query]);
  const clampedIdx = Math.min(activeIdx, Math.max(0, filtered.length - 1));

  useEffect(() => {
    if (open) {
      setQuery("");
      setActiveIdx(0);
    }
  }, [open]);

  useEffect(() => {
    setActiveIdx(0);
  }, [query]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onClose();
      } else if (e.key === "ArrowDown") {
        e.preventDefault();
        setActiveIdx((i) => Math.min(i + 1, Math.max(0, filtered.length - 1)));
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        setActiveIdx((i) => Math.max(0, i - 1));
      } else if (e.key === "Enter") {
        const target = filtered[clampedIdx];
        if (target) {
          e.preventDefault();
          onClose();
          target.action();
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, filtered, clampedIdx, onClose]);

  if (!open) return null;

  const runItem = (cmd: PaletteCommand | undefined) => {
    if (!cmd) return;
    onClose();
    cmd.action();
  };

  return (
    <div
      className="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="Быстрый переход (Command Palette)"
      onClick={onClose}
    >
      <div className="palette-card" onClick={(e) => e.stopPropagation()}>
        <div className="palette-input-row">
          <IconSearch size={16} />
          <input
            autoFocus
            className="palette-input"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Перейти к разделу, задаче, спецификации или действию..."
          />
          <span className="kbd-hint">Esc</span>
        </div>

        <div className="palette-list">
          {filtered.length === 0 ? (
            <div className="muted" style={{ padding: "14px 10px" }}>
              Ничего не найдено по запросу "{query}".
            </div>
          ) : (
            filtered.map((cmd, idx) => (
              <button
                key={cmd.id}
                type="button"
                className={idx === clampedIdx ? "palette-item active" : "palette-item"}
                onMouseEnter={() => setActiveIdx(idx)}
                onClick={() => runItem(cmd)}
              >
                <div style={{ minWidth: 0 }}>
                  <div style={{ fontWeight: 600, fontSize: "13.5px" }}>{cmd.title}</div>
                  {cmd.subtitle && <div className="muted break-anywhere">{cmd.subtitle}</div>}
                </div>
                <span className="badge">{cmd.group}</span>
              </button>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
