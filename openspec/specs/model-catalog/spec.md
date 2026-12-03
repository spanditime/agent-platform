# model-catalog Specification

## Purpose

The model catalog lets Agent Platform own provider connections and model choices centrally, with a separate mapping from each project's workload kinds to approved models.

## Requirements

### Requirement: Control-plane ChatGPT connection
The control plane SHALL let an authorized administrator connect a ChatGPT account through browser authorization, validate the granted identity and plan-use permission, and store renewable credentials in protected control-plane storage. [Source: `docs/product/governance.md`, configurable models; OpenAI Sign in with ChatGPT open-source integration.]

#### Scenario: Connect account
- **WHEN** an administrator completes browser authorization and grants ChatGPT plan use
- **THEN** the control plane makes the connection available for model registration without exposing its credentials

#### Scenario: Missing plan permission
- **WHEN** browser authorization completes without ChatGPT plan-use permission
- **THEN** the connection cannot issue runnable claims

### Requirement: Browser configuration of the credential key
An administrator SHALL be able to generate or import the credential encryption key through a loopback control-plane settings page. The control plane SHALL keep the key outside the database and managed repositories and SHALL expose only configured status through the API. A replacement SHALL NOT strand an existing encrypted connection. [Source: user-directed control-plane web configuration; `docs/governance/policy.yaml`, GOV-013.]

#### Scenario: Generate key in settings
- **WHEN** an authorized administrator generates a key in the local settings page
- **THEN** the control plane stores a new private key file and returns only configured status

#### Scenario: Recover existing connection
- **WHEN** an administrator imports a key for an existing encrypted connection
- **THEN** the control plane accepts it only if it decrypts the saved connection

### Requirement: Control-plane model registry
The control plane SHALL own versioned model records identified by stable IDs, including provider ID, runtime model name and enabled state. Only authorized administrators SHALL change these records. [Source: `docs/product/governance.md`, role configuration and no hardcoded model IDs.]

#### Scenario: Administrator registers a model
- **WHEN** an authorized administrator registers a valid new model ID and configuration
- **THEN** the control plane stores a new revision addressable by that ID

#### Scenario: Unauthorized change
- **WHEN** a worker attempts to change a model record
- **THEN** the control plane rejects the request without changing the catalog

### Requirement: OpenAI-compatible API connection
The control plane SHALL let an authorized administrator register an OpenAI-compatible API endpoint and key, encrypt the key at rest, and use it only from the control-plane inference proxy for an active attempt. The worker and managed repository SHALL receive only a bounded proxy grant. The initial compatible protocol SHALL be OpenAI Chat Completions. [Source: user request for DeepSeek testing; `docs/governance/policy.yaml`, GOV-013.]

#### Scenario: DeepSeek bugfix mapping
- **WHEN** an administrator connects DeepSeek, registers `deepseek-flash`, and maps a project's `bugfix` kind to that model ID
- **THEN** a bugfix claim invokes the configured API through the control plane without disclosing the DeepSeek key

#### Scenario: Disable or rotate connection
- **WHEN** an administrator disables or rotates an API connection
- **THEN** an existing attempt grant cannot continue using the old connection revision

### Requirement: Project workload mapping
The control plane SHALL store versioned, administrator-managed mappings from each project and workload kind to a catalog model ID. Mappings SHALL be inspectable and changeable through control-plane project settings, without changing the managed repository. [Source: `docs/product/project-contract.md`, workload kind; user-directed platform configuration.]

#### Scenario: Different project choices
- **WHEN** two projects map development to different enabled models
- **THEN** each project's development task selects its own configured model

#### Scenario: Update project choice
- **WHEN** an administrator changes a project's bugfix mapping
- **THEN** later claims use the new mapping without a repository revision

### Requirement: Infrastructure-independent task definition
Managed-project task definitions SHALL declare a workload kind but SHALL NOT name a provider, model ID, endpoint, or credential. The control plane SHALL reject an unknown workload kind. [Source: `docs/product/project-contract.md`, task workload kind; user-directed platform configuration.]

#### Scenario: Task declares kind
- **WHEN** a repository task declares `planning`, `development`, or `bugfix`
- **THEN** the task is stored without infrastructure model settings

#### Scenario: Task embeds model configuration
- **WHEN** a repository task attempts to set a model or provider
- **THEN** the control plane rejects that setting rather than treating it as an override

### Requirement: Claim-time model resolution
The control plane SHALL resolve the task's project and workload kind through the current project mapping when issuing a claim and SHALL pin the mapping, model, and provider connection revisions to the attempt. It SHALL NOT issue a runnable claim if any required configuration is missing, disabled, or uncredentialed. [Source: `docs/architecture/scheduling-and-workers.md`, control-plane claim authority.]

#### Scenario: Enabled model
- **WHEN** an eligible task's project and kind map to an enabled model on an authorized provider connection
- **THEN** the claim carries the resolved runtime model and the attempt records the mapping, model, and provider revisions

#### Scenario: Unavailable model
- **WHEN** an eligible task has no mapping, or its mapped model or provider is absent, disabled, or lacks required credentials
- **THEN** no runnable claim is issued and the task exposes an actionable configuration error

### Requirement: Bounded credential delivery
The control plane SHALL keep provider credentials outside managed repositories and SHALL give an authorized worker only an attempt-scoped inference grant. The control plane SHALL enforce the pinned model and active lease when proxying inference. Real provider credentials SHALL NOT appear in claims, task definitions, durable attempt results, logs, or API responses to project readers. [Source: `docs/governance/policy.yaml`, GOV-013.]

#### Scenario: Authorized worker claim
- **WHEN** an authorized worker receives a claim for a credentialed model
- **THEN** the worker can invoke the runtime using the credential for that attempt

#### Scenario: Project reader inspects task
- **WHEN** a project reader retrieves a task or attempt result
- **THEN** no model credential is disclosed

### Requirement: Worker model independence
The worker SHALL execute with the model resolved in its claim and SHALL NOT require a deployment model setting or use a worker-local fallback model. [Source: `docs/architecture/scheduling-and-workers.md`, claim protocol.]

#### Scenario: Worker starts without model setting
- **WHEN** a correctly configured worker starts without `AP_WORKER_MODEL` and receives a valid claim
- **THEN** it invokes the project-supplied runtime with the claim's resolved model

#### Scenario: Claim omits model
- **WHEN** a worker receives a claim without a resolved model
- **THEN** it reports a configuration failure without invoking the runtime
