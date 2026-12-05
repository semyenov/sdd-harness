export type Role = "admin" | "member" | "viewer";
export type SDDPhase = "spec" | "implement" | "review";
export type TaskStatus = "todo" | "in_progress" | "in_review" | "done" | "archived";
export type ContextZone = "confirmed" | "team" | "private";
export type SpecStatus = "draft" | "approved" | "superseded";
export type ProposalKind = "decision" | "note" | "spec_delta";
export type ProposalStatus = "pending" | "publishing" | "approved" | "rejected";
export type ContextLayer = "l0" | "l1" | "l2";

export interface HealthStatus {
  status: string;
  postgres_ok: boolean;
  openviking_ok: boolean;
}

export interface PublicActor {
  id: string;
  name: string;
  role: Role;
  active: boolean;
}

export interface MeProfile {
  id: string;
  name: string;
  role: Role;
  auth_mode?: "cookie" | "token";
  csrf_token?: string;
}

export interface SessionResponse {
  actor: PublicActor;
  csrf_token: string;
  expires_at: string;
}

export interface Task {
  id: string;
  ticket_key?: string;
  title: string;
  description: string;
  status: TaskStatus;
  phase: SDDPhase;
  assignee_actor_id?: string;
  created_by: string;
  spec_id?: string;
  spec_slug?: string;
  pinned_uris: string[];
  pins_count: number;
  proposals_count: number;
  revision: number;
  created_at: string;
  updated_at: string;
}

export interface TaskPinDetail {
  material_id: string;
  title: string;
  viking_uri: string;
  zone: ContextZone;
  pinned_sha256: string;
  latest_sha256: string;
  outdated: boolean;
  source_version?: string;
}

export interface ProposalRecord {
  id: string;
  spec_id?: string;
  task_uuid?: string;
  author_actor_id: string;
  kind: ProposalKind;
  title: string;
  blob_sha256: string;
  body_text: string;
  status: ProposalStatus;
  reason?: string;
  reviewed_by?: string;
  reviewed_at?: string;
  published_material_id?: string;
  created_at: string;
}

export interface CheckResult {
  name: string;
  passed: boolean;
  exit_code: number;
  duration_ms: number;
  output?: string;
}

export interface Admission {
  id: string;
  session_id: string;
  actor_id: string;
  repo_name: string;
  branch_name: string;
  commit_sha: string;
  spec_id: string;
  spec_sha256: string;
  checks_passed: boolean;
  checks: CheckResult[];
  created_at: string;
}

export interface TaskDetailResponse {
  task: Task;
  pins: TaskPinDetail[];
  proposals: ProposalRecord[];
  admissions: Admission[];
}

export interface SpecRecord {
  id: string;
  slug: string;
  title: string;
  source_material_id?: string;
  current_sha256: string;
  status: SpecStatus;
  approved_sha256?: string;
  approved_by?: string;
  approved_at?: string;
  revision: number;
  updated_at: string;
  body_text?: string;
}

export interface SearchHit {
  material_id: string;
  external_key: string;
  zone: ContextZone;
  viking_uri: string;
  title: string;
  snippet: string;
  blob_sha256: string;
  source_version: string;
  score: number;
}

export interface ContextPackMaterial {
  material_id: string;
  title: string;
  zone: ContextZone;
  viking_uri: string;
  blob_sha256: string;
  source_version: string;
  reason: "pinned" | "team_decision" | "fts" | "semantic" | string;
  score?: number;
  body_text: string;
}

export interface ContextPackResponse {
  spec?: SpecRecord;
  materials: ContextPackMaterial[];
  total_bytes: number;
  semantic_used: boolean;
}

export interface ContextTreeNode {
  uri: string;
  name: string;
  is_dir: boolean;
  abstract?: string;
  material_id?: string;
  zone?: ContextZone;
  source_version?: string;
  blob_sha256?: string;
  children?: ContextTreeNode[];
}

export interface ContextTreeResponse {
  root_uri: string;
  source: "openviking" | "postgres_fallback";
  degraded: boolean;
  warning?: string;
  nodes: ContextTreeNode[];
}

export interface ContextNodeMaterial {
  id: string;
  title: string;
  zone: ContextZone;
  revision: number;
  source_version?: string;
  blob_sha256: string;
  toc?: Array<{ level: number; title: string; slug: string; line: number }>;
  provenance?: Record<string, unknown>;
}

export interface ContextNodeResponse {
  uri: string;
  is_dir: boolean;
  layer: ContextLayer;
  source: "openviking" | "postgres_fallback";
  degraded: boolean;
  warning?: string;
  content: string;
  material?: ContextNodeMaterial;
}

export interface ContextSkillItem {
  uri: string;
  name: string;
  description: string;
  content: string;
}

export interface ContextSkillsResponse {
  source: "openviking" | "postgres_fallback";
  degraded: boolean;
  warning?: string;
  skills: ContextSkillItem[];
}

export interface SourceRecord {
  id: string;
  kind: string;
  name: string;
  config: Record<string, unknown>;
  last_synced_at?: string;
  last_error?: string;
  enabled: boolean;
}

export interface AuditEvent {
  occurred_at: string;
  actor_id: string;
  agent_kind: string;
  session_id: string;
  phase: SDDPhase;
  hook_event: string;
  tool_name?: string;
  decision: string;
  reason?: string;
  file_path?: string;
  file_sha256?: string;
  command_sha256?: string;
  duration_ms: number;
}

export interface URIOwnershipRecord {
  viking_uri: string;
  source_id: string;
  external_key: string;
  material_id: string;
  desired_generation: number;
  confirmed_generation: number;
  confirmed_version_id: string;
  confirmed_sha256: string;
  publication_status: string;
  last_error?: string;
  updated_at: string;
}

export interface URIOwnershipConflict {
  id: number;
  viking_uri: string;
  owner_source_id: string;
  owner_external_key: string;
  claimant_source_id: string;
  claimant_external_key: string;
  reason: string;
  created_at: string;
}

export interface StreamEventEnvelope {
  version?: string;
  epoch?: string;
  cursor?: string;
  seq: number;
  kind: string;
  entity_id: string;
  spec_id?: string;
  revision: number;
  summary: string;
  payload?: Record<string, unknown>;
  created_at: string;
}
