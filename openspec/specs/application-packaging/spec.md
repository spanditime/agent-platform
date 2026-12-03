# application-packaging Specification

## Purpose

Application packaging lets operators build the implemented platform executables from the repository flake and configure them as reusable NixOS services.

## Requirements

### Requirement: Buildable application packages
The flake SHALL expose `packages.control-plane`, `packages.agent-worker`, and `packages.default` for each supported Linux system; the default SHALL be the control-plane package. Each package SHALL contain the corresponding executable built from pinned source and dependencies. [Source: `docs/architecture/repository-layout.md`; newly proposed earlier slice of M8.]

#### Scenario: Build declared packages
- **WHEN** an operator builds each declared application package from the locked flake
- **THEN** each build succeeds and contains the corresponding runnable executable

### Requirement: Reusable service modules
The flake SHALL expose `nixosModules.control-plane` and `nixosModules.agent-worker` with separately enableable services, configurable runtime settings and an explicit package override. Enabled services SHALL run with dedicated service identities and SHALL leave secrets outside the Nix store. [Source: `docs/architecture/components.md` and `docs/product/roadmap.md`; newly proposed.]

#### Scenario: Enable a service
- **WHEN** an operator enables either module with a valid runtime configuration
- **THEN** the evaluated system contains a service that invokes the selected package under its dedicated identity

#### Scenario: Leave service disabled
- **WHEN** a module is imported without enabling its service
- **THEN** it adds no running service

### Requirement: Packaging checks
The flake SHALL expose checks that build the application packages and evaluate both service modules on supported Linux systems. [Source: `docs/architecture/validation.md`; newly proposed.]

#### Scenario: Run flake checks
- **WHEN** a developer runs the documented packaging validation target
- **THEN** package build or module evaluation errors cause that target to fail

### Requirement: Development shell continuity
The flake SHALL continue to expose `devShells.default` with the platform development tools. [Source: `docs/architecture/technology-stack.md`; implemented baseline retained by this change.]

#### Scenario: Enter development shell
- **WHEN** a developer enters the default shell for a supported system
- **THEN** the existing development toolchain remains available
