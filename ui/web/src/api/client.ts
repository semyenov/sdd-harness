import type {
  Admission,
  AuditEvent,
  ContextLayer,
  ContextNodeResponse,
  ContextPackResponse,
  ContextSkillsResponse,
  ContextTreeResponse,
  HealthStatus,
  MeProfile,
  ProposalKind,
  ProposalRecord,
  ProposalStatus,
  PublicActor,
  SDDPhase,
  SearchHit,
  SessionResponse,
  SourceRecord,
  SpecRecord,
  Task,
  TaskDetailResponse,
  TaskStatus,
  URIOwnershipConflict,
  URIOwnershipRecord,
} from "./types";

export class ApiError extends Error {
  status: number;
  detail: string;

  constructor(status: number, detail: string) {
    super(detail || `HTTP ${status}`);
    this.name = "ApiError";
    this.status = status;
    this.detail = detail || `HTTP ${status}`;
  }
}

export type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export interface ApiClientOptions {
  baseUrl?: string;
  fetchFn?: FetchLike;
  onUnauthorized?: () => void;
}

const MUTATING_METHODS = new Set(["POST", "PUT", "PATCH", "DELETE"]);

export class ControlPlaneClient {
  private baseUrl: string;
  private fetchFn: FetchLike;
  private csrfToken = "";
  private onUnauthorized?: () => void;

  constructor(opts: ApiClientOptions = {}) {
    this.baseUrl = (opts.baseUrl ?? "").replace(/\/+$/, "");
    this.fetchFn = opts.fetchFn ?? ((input, init) => fetch(input, init));
    this.onUnauthorized = opts.onUnauthorized;
  }

  setCSRFToken(token: string) {
    this.csrfToken = token || "";
  }

  getCSRFToken(): string {
    return this.csrfToken;
  }

  private async request<T>(
    method: string,
    path: string,
    body?: unknown,
    opts: { skipAuthRedirect?: boolean } = {},
  ): Promise<T> {
    const headers: Record<string, string> = {
      Accept: "application/json",
    };
    if (body !== undefined) {
      headers["Content-Type"] = "application/json";
    }
    if (MUTATING_METHODS.has(method.toUpperCase()) && this.csrfToken && path !== "/api/v1/auth/session") {
      headers["X-CSRF-Token"] = this.csrfToken;
    }
    if (method.toUpperCase() === "DELETE" && path === "/api/v1/auth/session" && this.csrfToken) {
      headers["X-CSRF-Token"] = this.csrfToken;
    }

    const resp = await this.fetchFn(this.baseUrl + path, {
      method,
      credentials: "same-origin",
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });

    if (resp.status === 401 && !opts.skipAuthRedirect && this.onUnauthorized) {
      this.csrfToken = "";
      this.onUnauthorized();
    }

    if (resp.status === 204) {
      return undefined as T;
    }

    const text = await resp.text();
    let parsed: Record<string, unknown> | null = null;
    if (text) {
      try {
        parsed = JSON.parse(text) as Record<string, unknown>;
      } catch {
        parsed = null;
      }
    }

    if (!resp.ok) {
      const detail =
        (parsed && typeof parsed.detail === "string" && parsed.detail) ||
        (parsed && typeof parsed.title === "string" && parsed.title) ||
        (parsed && typeof parsed.error === "string" && parsed.error) ||
        text ||
        `HTTP ${resp.status}`;
      throw new ApiError(resp.status, detail);
    }

    return (parsed as T) ?? (undefined as T);
  }

  async health(): Promise<HealthStatus> {
    return this.request<HealthStatus>("GET", "/health", undefined, { skipAuthRedirect: true });
  }

  async login(token: string): Promise<SessionResponse> {
    const res = await this.request<SessionResponse>(
      "POST",
      "/api/v1/auth/session",
      { token },
      { skipAuthRedirect: true },
    );
    this.setCSRFToken(res.csrf_token);
    return res;
  }

  async logout(): Promise<void> {
    try {
      await this.request("DELETE", "/api/v1/auth/session", undefined, { skipAuthRedirect: true });
    } finally {
      this.setCSRFToken("");
    }
  }

  async me(): Promise<MeProfile> {
    const profile = await this.request<MeProfile>("GET", "/api/v1/me", undefined, {
      skipAuthRedirect: true,
    });
    if (profile.csrf_token) {
      this.setCSRFToken(profile.csrf_token);
    }
    return profile;
  }

  async listActors(): Promise<PublicActor[]> {
    const res = await this.request<{ actors: PublicActor[] }>("GET", "/api/v1/actors");
    return res.actors ?? [];
  }

  workflowDecision(id: string) {
    return this.request<{ text: string; reviewer: string; reviewer_public_key?: string }>(
      "GET", "/api/v1/tasks/" + encodeURIComponent(id) + "/workflow/decision",
    );
  }

  workflowDraft(id: string) {
    return this.request<{ draft: string; approved?: string; revision: number; events: {
      revision: number; decision_id?: string; operation: string; submission_id?: string; reason?: string; version?: string;
    }[]; versions: Record<string, import("../pages/DecisionSummary").Specification> }>(
      "GET", "/api/v1/tasks/" + encodeURIComponent(id) + "/workflow");
  }

  confirmWorkflowDecision(id: string, snapshot: string, signature: string) {
    return this.request<{ revision: number }>("POST",
      "/api/v1/tasks/" + encodeURIComponent(id) + "/workflow/decision/confirm", { snapshot, signature });
  }

  async listTasks(params: {
    status?: string;
    phase?: string;
    assignee?: string;
    spec_id?: string;
    q?: string;
    limit?: number;
  } = {}): Promise<Task[]> {
    const qs = new URLSearchParams();
    if (params.status) qs.set("status", params.status);
    if (params.phase) qs.set("phase", params.phase);
    if (params.assignee) qs.set("assignee", params.assignee);
    if (params.spec_id) qs.set("spec_id", params.spec_id);
    if (params.q) qs.set("q", params.q);
    if (params.limit) qs.set("limit", String(params.limit));
    const suffix = qs.toString() ? `?${qs.toString()}` : "";
    const res = await this.request<{ tasks: Task[] }>("GET", `/api/v1/tasks${suffix}`);
    return res.tasks ?? [];
  }

  async createTask(payload: {
    ticket_key?: string;
    title: string;
    description?: string;
    status?: TaskStatus;
    phase?: SDDPhase;
    assignee_actor_id?: string;
    spec_id?: string;
    pinned_uris?: string[];
  }): Promise<Task> {
    return this.request<Task>("POST", "/api/v1/tasks", payload);
  }

  async getTask(id: string): Promise<TaskDetailResponse> {
    return this.request<TaskDetailResponse>("GET", `/api/v1/tasks/${encodeURIComponent(id)}`);
  }

  async patchTask(
    id: string,
    payload: {
      expected_revision: number;
      ticket_key?: string;
      title?: string;
      description?: string;
      status?: TaskStatus;
      phase?: SDDPhase;
      assignee_actor_id?: string;
      spec_id?: string;
      pinned_uris?: string[];
    },
  ): Promise<Task> {
    return this.request<Task>("PATCH", `/api/v1/tasks/${encodeURIComponent(id)}`, payload);
  }

  async setTaskPin(taskId: string, materialId: string, expected: string, next: string): Promise<void> {
    await this.request("PUT", `/api/v1/tasks/${encodeURIComponent(taskId)}/pins/${encodeURIComponent(materialId)}`, {
      expected,
      next,
    });
  }

  async assembleContextPack(payload: {
    task_id?: string;
    query?: string;
    spec_slug?: string;
    pinned_uris?: string[];
    include_team_decisions?: boolean;
    limit?: number;
    max_bytes?: number;
  }): Promise<ContextPackResponse> {
    return this.request<ContextPackResponse>("POST", "/api/v1/context/pack", payload);
  }

  async getContextTree(uri = "viking://resources", depth = 3): Promise<ContextTreeResponse> {
    const qs = new URLSearchParams({ uri, depth: String(depth) });
    return this.request<ContextTreeResponse>("GET", `/api/v1/context/tree?${qs.toString()}`);
  }

  async getContextNode(uri: string, layer: ContextLayer = "l2"): Promise<ContextNodeResponse> {
    const qs = new URLSearchParams({ uri, layer });
    return this.request<ContextNodeResponse>("GET", `/api/v1/context/node?${qs.toString()}`);
  }

  async listContextSkills(): Promise<ContextSkillsResponse> {
    return this.request<ContextSkillsResponse>("GET", "/api/v1/context/skills");
  }

  async searchContext(q: string, zone = "", limit = 20): Promise<SearchHit[]> {
    const qs = new URLSearchParams({ q, limit: String(limit) });
    if (zone && zone !== "all") {
      qs.set("zone", zone);
    }
    const res = await this.request<{ hits: SearchHit[] }>("GET", `/api/v1/search?${qs.toString()}`);
    return res.hits ?? [];
  }

  async listSpecs(): Promise<SpecRecord[]> {
    const res = await this.request<{ specs: SpecRecord[] }>("GET", "/api/v1/specs");
    return res.specs ?? [];
  }

  async getSpec(slug: string): Promise<SpecRecord> {
    return this.request<SpecRecord>("GET", `/api/v1/specs/${encodeURIComponent(slug)}`);
  }

  async approveSpec(slug: string, expectedSha256: string, expectedRevision: number): Promise<SpecRecord> {
    return this.request<SpecRecord>("POST", `/api/v1/specs/${encodeURIComponent(slug)}/approve`, {
      expected_sha256: expectedSha256,
      expected_revision: expectedRevision,
    });
  }

  async listProposals(status: ProposalStatus | "all" = "pending"): Promise<ProposalRecord[]> {
    const qs = status && status !== "all" ? `?status=${encodeURIComponent(status)}` : "";
    const res = await this.request<{ proposals: ProposalRecord[] }>("GET", `/api/v1/proposals${qs}`);
    return res.proposals ?? [];
  }

  async createProposal(payload: {
    title: string;
    body: string;
    kind: ProposalKind;
    spec_id?: string;
    task_uuid?: string;
  }): Promise<ProposalRecord> {
    return this.request<ProposalRecord>("POST", "/api/v1/proposals", payload);
  }

  async approveProposal(id: string, expectedSha256: string): Promise<ProposalRecord> {
    return this.request<ProposalRecord>("POST", `/api/v1/proposals/${encodeURIComponent(id)}/approve`, {
      expected_sha256: expectedSha256,
    });
  }

  async rejectProposal(id: string, expectedSha256: string, reason?: string): Promise<ProposalRecord> {
    return this.request<ProposalRecord>("POST", `/api/v1/proposals/${encodeURIComponent(id)}/reject`, {
      expected_sha256: expectedSha256,
      reason: reason || undefined,
    });
  }

  async listSources(): Promise<SourceRecord[]> {
    const res = await this.request<{ sources: SourceRecord[] }>("GET", "/api/v1/sources");
    return res.sources ?? [];
  }

  async syncSources(payload: { source_name?: string; republish_openviking?: boolean } = {}): Promise<{
    queued: boolean;
    republished?: number;
  }> {
    return this.request<{ queued: boolean; republished?: number }>("POST", "/api/v1/sources/sync", payload);
  }

  async listAdmissions(specId = "", limit = 50): Promise<Admission[]> {
    const qs = new URLSearchParams({ limit: String(limit) });
    if (specId) qs.set("spec_id", specId);
    const res = await this.request<{ admissions: Admission[] }>("GET", `/api/v1/admissions?${qs.toString()}`);
    return res.admissions ?? [];
  }

  async listAudit(params: { session_id?: string; decision?: string; limit?: number } = {}): Promise<AuditEvent[]> {
    const qs = new URLSearchParams({ limit: String(params.limit ?? 100) });
    if (params.session_id) qs.set("session_id", params.session_id);
    if (params.decision) qs.set("decision", params.decision);
    const res = await this.request<{ events: AuditEvent[] }>("GET", `/api/v1/audit?${qs.toString()}`);
    return res.events ?? [];
  }

  async listOwnership(): Promise<URIOwnershipRecord[]> {
    const res = await this.request<{ owners: URIOwnershipRecord[] }>("GET", "/api/v1/context/ownership");
    return res.owners ?? [];
  }

  async listOwnershipConflicts(limit = 100): Promise<URIOwnershipConflict[]> {
    const res = await this.request<{ conflicts: URIOwnershipConflict[] }>(
      "GET",
      `/api/v1/context/ownership/conflicts?limit=${limit}`,
    );
    return res.conflicts ?? [];
  }

  async transferOwnership(payload: {
    viking_uri: string;
    new_source_id: string;
    new_external_key: string;
    new_material_id: string;
    transition_key?: string;
  }): Promise<{ ownership: URIOwnershipRecord; intent?: Record<string, unknown> }> {
    return this.request<{ ownership: URIOwnershipRecord; intent?: Record<string, unknown> }>(
      "POST",
      "/api/v1/context/ownership/transfer",
      payload,
    );
  }
}
