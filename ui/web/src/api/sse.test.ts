import { describe, expect, test } from "bun:test";
import type { FetchLike } from "./client";
import { parseSSEChunks, startRecoverySSE } from "./sse";
import type { StreamEventEnvelope } from "./types";

describe("SSE recovery.v1 client", () => {
  test("parseSSEChunks handles split buffers, comments, and multiple frames", () => {
    const part1 = ": heartbeat\n\nid: 10\nevent: task.created\ndata: {\"seq\":10,\"kind\":\"task.created\"}\n\nid: 11\nevent: task.upd";
    const r1 = parseSSEChunks(part1);
    expect(r1.frames).toHaveLength(1);
    expect(r1.frames[0]).toEqual({
      id: "10",
      event: "task.created",
      data: '{"seq":10,"kind":"task.created"}',
    });

    const part2 = `${r1.remainder}ated\ndata: {"seq":11,"kind":"task.updated"}\n\n`;
    const r2 = parseSSEChunks(part2);
    expect(r2.frames).toHaveLength(1);
    expect(r2.frames[0].id).toBe("11");
    expect(r2.remainder).toBe("");
  });

  test("startRecoverySSE sends Recovery-Version: recovery.v1 and reconnects with Last-Event-ID and deduplication", async () => {
    const seenHeaders: Array<Record<string, string>> = [];
    const received: StreamEventEnvelope[] = [];
    let attempt = 0;

    const makeStream = (chunks: string[]) =>
      new ReadableStream<Uint8Array>({
        start(controller) {
          const enc = new TextEncoder();
          for (const ch of chunks) {
            controller.enqueue(enc.encode(ch));
          }
          controller.close();
        },
      });

    let resolveSecondEvent!: () => void;
    const secondEventPromise = new Promise<void>((r) => {
      resolveSecondEvent = r;
    });

    const mockFetch: FetchLike = async (_input, init) => {
      seenHeaders.push((init?.headers ?? {}) as Record<string, string>);
      attempt++;
      if (attempt === 1) {
        return new Response(
          makeStream([
            'id: 42\nevent: task.updated\ndata: {"seq":42,"epoch":"e1","kind":"task.updated","entity_id":"t1","revision":2,"summary":"ok","created_at":"2026-12-05T00:00:00Z"}\n\n',
          ]),
          { status: 200, headers: { "Content-Type": "text/event-stream", "Stream-Epoch": "e1" } },
        );
      }
      // Повторное подключение возвращает дубликат 42 и новое событие 43.
      return new Response(
        makeStream([
          'id: 42\nevent: task.updated\ndata: {"seq":42,"epoch":"e1","kind":"task.updated","entity_id":"t1","revision":2,"summary":"dup","created_at":"2026-12-05T00:00:00Z"}\n\n',
          'id: 43\nevent: spec.updated\ndata: {"seq":43,"epoch":"e1","kind":"spec.updated","entity_id":"s1","revision":1,"summary":"new","created_at":"2026-12-05T00:01:00Z"}\n\n',
        ]),
        { status: 200, headers: { "Content-Type": "text/event-stream", "Stream-Epoch": "e1" } },
      );
    };

    const stop = startRecoverySSE({
      url: "/api/v1/events",
      fetchFn: mockFetch,
      initialBackoffMs: 10,
      maxBackoffMs: 20,
      onEvent: (ev) => {
        received.push(ev);
        if (ev.seq === 43) {
          resolveSecondEvent();
        }
      },
    });

    await secondEventPromise;
    stop();

    expect(seenHeaders.length).toBeGreaterThanOrEqual(2);
    expect(seenHeaders[0]["Recovery-Version"]).toBe("recovery.v1");
    expect(seenHeaders[1]["Recovery-Version"]).toBe("recovery.v1");
    expect(seenHeaders[1]["Last-Event-ID"]).toBe("42");
    expect(seenHeaders[1]["Stream-Epoch"]).toBe("e1");
    expect(received.map((e) => e.seq)).toEqual([42, 43]);
  });

  test("handles 409 replay_gap with boundary, 409 stream_reset epoch restart, and 401 onUnauthorized", async () => {
    const seenHeaders: Array<Record<string, string>> = [];
    const received: StreamEventEnvelope[] = [];
    let attempt = 0;
    let unauthorized = false;

    const makeStream = (chunks: string[]) =>
      new ReadableStream<Uint8Array>({
        start(controller) {
          const enc = new TextEncoder();
          for (const ch of chunks) controller.enqueue(enc.encode(ch));
          controller.close();
        },
      });

    let resolveDone!: () => void;
    const donePromise = new Promise<void>((r) => {
      resolveDone = r;
    });

    const mockFetch: FetchLike = async (_input, init) => {
      seenHeaders.push((init?.headers ?? {}) as Record<string, string>);
      attempt++;
      if (attempt === 1) {
        // Первый запрос попадает в replay_gap с boundary=50.
        return new Response(JSON.stringify({ error: "replay_gap", epoch: "e2", boundary: "50" }), { status: 409 });
      }
      if (attempt === 2) {
        return new Response(
          makeStream([
            'id: 51\nevent: task.updated\ndata: {"seq":51,"epoch":"e2","kind":"task.updated","entity_id":"t1","revision":2,"summary":"after gap","created_at":"2026-12-05T00:00:00Z"}\n\n',
          ]),
          { status: 200, headers: { "Content-Type": "text/event-stream", "Stream-Epoch": "e2" } },
        );
      }
      if (attempt === 3) {
        // Смена эпохи без boundary -> сброс highestSeq до 0.
        return new Response(JSON.stringify({ error: "stream_reset", epoch: "e3" }), { status: 409 });
      }
      if (attempt === 4) {
        return new Response(
          makeStream([
            'id: 1\nevent: spec.updated\ndata: {"seq":1,"epoch":"e3","kind":"spec.updated","entity_id":"s1","revision":1,"summary":"epoch3","created_at":"2026-12-05T00:00:00Z"}\n\n',
          ]),
          { status: 200, headers: { "Content-Type": "text/event-stream", "Stream-Epoch": "e3" } },
        );
      }
      return new Response("unauthorized", { status: 401 });
    };

    const stop = startRecoverySSE({
      url: "/api/v1/events",
      fetchFn: mockFetch,
      initialBackoffMs: 5,
      maxBackoffMs: 10,
      onEvent: (ev) => {
        received.push(ev);
      },
      onUnauthorized: () => {
        unauthorized = true;
        resolveDone();
      },
    });

    await donePromise;
    stop();

    expect(seenHeaders[1]["Last-Event-ID"]).toBe("50");
    expect(seenHeaders[1]["Stream-Epoch"]).toBe("e2");
    expect(seenHeaders[3]["Last-Event-ID"]).toBeUndefined();
    expect(seenHeaders[3]["Stream-Epoch"]).toBe("e3");
    expect(received.map((e) => `${e.epoch}:${e.seq}`)).toEqual(["e2:51", "e3:1"]);
    expect(unauthorized).toBe(true);
  });
});
