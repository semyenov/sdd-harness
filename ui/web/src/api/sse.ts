import type { FetchLike } from "./client";
import type { StreamEventEnvelope } from "./types";

export type SSEConnectionState = "connecting" | "connected" | "reconnecting" | "closed";

export interface ParsedSSEFrame {
  id?: string;
  event?: string;
  data: string;
}

/**
 * Потоковый парсер фреймов SSE (разделитель -- пустая строка \n\n или \r\n\r\n).
 */
export function parseSSEChunks(buffer: string): { frames: ParsedSSEFrame[]; remainder: string } {
  const normalized = buffer.replace(/\r\n/g, "\n");
  const blocks = normalized.split("\n\n");
  const remainder = blocks.pop() ?? "";
  const frames: ParsedSSEFrame[] = [];

  for (const block of blocks) {
    if (!block.trim()) continue;
    let id: string | undefined;
    let event: string | undefined;
    const dataLines: string[] = [];

    for (const line of block.split("\n")) {
      if (line.startsWith(":")) {
        continue; // heartbeat comment
      }
      const sep = line.indexOf(":");
      const field = sep >= 0 ? line.slice(0, sep) : line;
      let val = sep >= 0 ? line.slice(sep + 1) : "";
      if (val.startsWith(" ")) val = val.slice(1);
      if (field === "id") {
        id = val;
      } else if (field === "event") {
        event = val;
      } else if (field === "data") {
        dataLines.push(val);
      }
    }

    if (dataLines.length > 0) {
      frames.push({ id, event, data: dataLines.join("\n") });
    }
  }

  return { frames, remainder };
}

export interface RecoverySSEOptions {
  url?: string;
  fetchFn?: FetchLike;
  onEvent: (ev: StreamEventEnvelope) => void;
  onStateChange?: (state: SSEConnectionState, errMsg?: string) => void;
  onUnauthorized?: () => void;
  initialBackoffMs?: number;
  maxBackoffMs?: number;
}

/**
 * Подключается к GET /api/v1/events через fetch ReadableStream с обязательным заголовком
 * Recovery-Version: recovery.v1, переподключается с Last-Event-ID и Stream-Epoch и дедуплицирует seq.
 */
export function startRecoverySSE(opts: RecoverySSEOptions): () => void {
  const url = opts.url ?? "/api/v1/events";
  const fetchFn = opts.fetchFn ?? ((input, init) => fetch(input, init));
  const initialBackoff = opts.initialBackoffMs ?? 1000;
  const maxBackoff = opts.maxBackoffMs ?? 15000;

  let stopped = false;
  let controller: AbortController | null = null;
  let lastEventId = "";
  let streamEpoch = "";
  let highestSeq = 0;
  let backoff = initialBackoff;

  const sleep = (ms: number) =>
    new Promise<void>((resolve) => {
      const timer = setTimeout(resolve, ms);
      if (controller) {
        controller.signal.addEventListener(
          "abort",
          () => {
            clearTimeout(timer);
            resolve();
          },
          { once: true },
        );
      }
    });

  const loop = async () => {
    while (!stopped) {
      controller = new AbortController();
      opts.onStateChange?.(lastEventId ? "reconnecting" : "connecting");

      const headers: Record<string, string> = {
        Accept: "text/event-stream",
        "Recovery-Version": "recovery.v1",
      };
      if (lastEventId) {
        headers["Last-Event-ID"] = lastEventId;
      }
      if (streamEpoch) {
        headers["Stream-Epoch"] = streamEpoch;
      }

      try {
        const resp = await fetchFn(url, {
          method: "GET",
          credentials: "same-origin",
          headers,
          signal: controller.signal,
        });

        if (!resp.ok) {
          if (resp.status === 401) {
            opts.onStateChange?.("closed", "Сессия истекла");
            opts.onUnauthorized?.();
            return;
          }
          // При replay_gap (retention_boundary > 0) или смене эпохи (stream_reset) синхронизируем курсор и highestSeq.
          if (resp.status === 409 || resp.status === 410) {
            let parsedErr: { epoch?: string; boundary?: string | number } | null = null;
            try {
              const txt = await resp.text();
              if (txt) parsedErr = JSON.parse(txt) as { epoch?: string; boundary?: string | number };
            } catch {
              parsedErr = null;
            }
            const nextEpoch = typeof parsedErr?.epoch === "string" ? parsedErr.epoch : "";
            const rawBoundary = parsedErr?.boundary;
            const numBoundary = rawBoundary !== undefined && rawBoundary !== null ? Number(rawBoundary) : NaN;
            if (Number.isFinite(numBoundary) && numBoundary > 0) {
              lastEventId = String(numBoundary);
              highestSeq = numBoundary;
              streamEpoch = nextEpoch;
            } else {
              lastEventId = "";
              highestSeq = 0;
              streamEpoch = nextEpoch;
            }
          }
          throw new Error(`SSE HTTP ${resp.status}`);
        }

        const headerEpoch = resp.headers.get("Stream-Epoch");
        if (headerEpoch) {
          streamEpoch = headerEpoch;
        }
        opts.onStateChange?.("connected");
        backoff = initialBackoff;

        if (!resp.body) {
          throw new Error("Empty SSE response body");
        }
        const reader = resp.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";

        while (!stopped) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const { frames, remainder } = parseSSEChunks(buffer);
          buffer = remainder;

          for (const frame of frames) {
            try {
              const parsed = JSON.parse(frame.data) as StreamEventEnvelope;
              if (parsed.epoch) {
                streamEpoch = parsed.epoch;
              }
              if (typeof parsed.seq === "number" && parsed.seq > 0) {
                if (parsed.seq <= highestSeq) {
                  continue; // дедупликация при переподключении без отката lastEventId
                }
                highestSeq = parsed.seq;
                lastEventId = String(parsed.seq);
              } else if (frame.id) {
                lastEventId = frame.id;
              }
              opts.onEvent(parsed);
            } catch {
              // пропускаем не-JSON служебные фреймы
            }
          }
        }
      } catch (err) {
        if (stopped) break;
        const msg = err instanceof Error ? err.message : "Ошибка SSE";
        opts.onStateChange?.("reconnecting", msg);
      }

      if (stopped) break;
      await sleep(backoff);
      backoff = Math.min(backoff * 2, maxBackoff);
    }
    opts.onStateChange?.("closed");
  };

  void loop();

  return () => {
    stopped = true;
    controller?.abort();
  };
}
