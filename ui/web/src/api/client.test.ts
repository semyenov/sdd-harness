import { describe, expect, test } from "bun:test";
import { ApiError, ControlPlaneClient, type FetchLike } from "./client";

describe("ControlPlaneClient", () => {
  test("login stores CSRF token in memory and attaches X-CSRF-Token on mutating calls", async () => {
    const calls: Array<{ url: string; method: string; headers: Record<string, string>; credentials?: RequestCredentials }> = [];

    const mockFetch: FetchLike = async (input, init) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      const headers = (init?.headers ?? {}) as Record<string, string>;
      calls.push({ url, method, headers, credentials: init?.credentials });

      if (url.endsWith("/api/v1/auth/session") && method === "POST") {
        return new Response(
          JSON.stringify({
            actor: { id: "dev-1", name: "Dev", role: "member", active: true },
            csrf_token: "csrf-secret-123",
            expires_at: "2026-12-06T00:00:00Z",
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );
      }
      if (url.endsWith("/api/v1/tasks") && method === "POST") {
        return new Response(
          JSON.stringify({ id: "task-1", title: "Test", revision: 1, pinned_uris: [] }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );
      }
      if (url.endsWith("/api/v1/auth/session") && method === "DELETE") {
        return new Response(JSON.stringify({ status: "logged_out" }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      }
      return new Response("{}", { status: 200 });
    };

    const client = new ControlPlaneClient({ fetchFn: mockFetch });
    const sess = await client.login("tok-dev");
    expect(sess.csrf_token).toBe("csrf-secret-123");
    expect(client.getCSRFToken()).toBe("csrf-secret-123");

    await client.createTask({ title: "New Task" });
    expect(calls[1].credentials).toBe("same-origin");
    expect(calls[1].headers["X-CSRF-Token"]).toBe("csrf-secret-123");

    await client.logout();
    expect(calls[2].headers["X-CSRF-Token"]).toBe("csrf-secret-123");
    expect(client.getCSRFToken()).toBe("");
  });

  test("surfaces HTTP 409 Conflict and HTTP 422 Unprocessable Entity as ApiError and triggers onUnauthorized on 401", async () => {
    let unauthorizedCalled = false;
    const mockFetch: FetchLike = async (input) => {
      const url = String(input);
      if (url.includes("/proposals")) {
        return new Response(JSON.stringify({ detail: "secret detected in proposal body" }), { status: 422 });
      }
      if (url.includes("/tasks/t1")) {
        return new Response(JSON.stringify({ detail: "task revision conflict: current revision is 3" }), { status: 409 });
      }
      return new Response(JSON.stringify({ detail: "unauthorized" }), { status: 401 });
    };

    const client = new ControlPlaneClient({
      fetchFn: mockFetch,
      onUnauthorized: () => {
        unauthorizedCalled = true;
      },
    });
    client.setCSRFToken("csrf-1");

    await expect(client.createProposal({ title: "T", body: "secret", kind: "note" })).rejects.toMatchObject({
      status: 422,
      detail: "secret detected in proposal body",
    });

    try {
      await client.patchTask("t1", { expected_revision: 1, title: "X" });
      throw new Error("expected patchTask to reject");
    } catch (err) {
      expect(err).toBeInstanceOf(ApiError);
      expect((err as ApiError).status).toBe(409);
    }

    await expect(client.listTasks()).rejects.toMatchObject({ status: 401 });
    expect(unauthorizedCalled).toBe(true);
    expect(client.getCSRFToken()).toBe("");
  });

  test("matches backend contracts for ownership, ownership transfer, and sources sync", async () => {
    let transferBody = "";
    const mockFetch: FetchLike = async (input, init) => {
      const url = String(input);
      if (url.endsWith("/api/v1/context/ownership")) {
        return new Response(
          JSON.stringify({
            owners: [
              {
                viking_uri: "viking://resources/specs/auth/spec.md",
                source_id: "src-1",
                external_key: "k1",
                material_id: "m1",
                desired_generation: 2,
                confirmed_generation: 2,
                confirmed_version_id: "v2",
                confirmed_sha256: "abc",
                publication_status: "confirmed",
                updated_at: "2026-12-05T00:00:00Z",
              },
            ],
          }),
          { status: 200 },
        );
      }
      if (url.endsWith("/api/v1/context/ownership/transfer")) {
        transferBody = String(init?.body ?? "");
        return new Response(
          JSON.stringify({
            ownership: {
              viking_uri: "viking://resources/specs/auth/spec.md",
              source_id: "src-2",
              external_key: "k2",
              material_id: "m2",
              desired_generation: 3,
              confirmed_generation: 2,
              confirmed_version_id: "v2",
              confirmed_sha256: "abc",
              publication_status: "pending",
              updated_at: "2026-12-05T00:00:00Z",
            },
            intent: { id: "int-1" },
          }),
          { status: 200 },
        );
      }
      if (url.endsWith("/api/v1/sources/sync")) {
        return new Response(JSON.stringify({ queued: true, republished: 5 }), { status: 200 });
      }
      return new Response("{}", { status: 200 });
    };

    const client = new ControlPlaneClient({ fetchFn: mockFetch });
    client.setCSRFToken("csrf-admin");

    const owners = await client.listOwnership();
    expect(owners).toHaveLength(1);
    expect(owners[0].source_id).toBe("src-1");

    const transferred = await client.transferOwnership({
      viking_uri: "viking://resources/specs/auth/spec.md",
      new_source_id: "src-2",
      new_external_key: "k2",
      new_material_id: "m2",
    });
    expect(JSON.parse(transferBody)).toMatchObject({
      new_source_id: "src-2",
      new_external_key: "k2",
      new_material_id: "m2",
    });
    expect(transferred.ownership.source_id).toBe("src-2");

    const syncRes = await client.syncSources({ republish_openviking: true });
    expect(syncRes.queued).toBe(true);
    expect(syncRes.republished).toBe(5);
  });
});
