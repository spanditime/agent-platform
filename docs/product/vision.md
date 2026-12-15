# Product vision

Agent Platform is a reusable self-hosted application that turns a repository into an agent code factory: humans author the specs (directly or through a product-agent pull request), and agents draft proposals, decompose tasks, implement and review continuously. A Go control plane makes eligibility, resource, approval and integration decisions; the only human interrupts are pull-request validation and questions the specs cannot resolve. Human review remains mandatory for integration.

Everything the factory needs — specs, tasks/iterations, roles, permissions, and the sandbox profile — lives in the repository; secrets are name-referenced and resolved by the platform. The same spec drives both a developer running an agent locally (audits, hotfixes) and the control plane running it autonomously inside Docker Sandboxes. A platform-native, configurable knowledge model (with OpenSpec as one adapter) powers the web interface and lets agents find already-resolved guidance without a human. See the [approved scope](scope.md) for boundaries and the [roadmap](roadmap.yaml) for staged delivery.

This repository is the first managed-project contract fixture. Codex and a human developer follow its knowledge, review and validation conventions manually until the platform can manage itself.
