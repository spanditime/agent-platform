#!/usr/bin/env node
// Builds a project registration payload with a valid fixture agent policy.
// Usage: fixture-agent-policy.mjs <projectId> <repositoryUrl> <sourceRevision> <outputFile> [allowedExtra...]
import fs from 'node:fs';

const [id, repositoryUrl, sourceRevision, outputFile, ...extraAllowed] = process.argv.slice(2);
if (!id || !repositoryUrl || !sourceRevision || !outputFile) {
  console.error('usage: fixture-agent-policy.mjs <projectId> <repositoryUrl> <sourceRevision> <outputFile> [allowedExtra...]');
  process.exit(2);
}
const protectedPaths = ['openspec/specs/**', 'docs/product/roadmap.yaml', 'docs/governance/policy.yaml', '.agents/roles/**', '.agent-platform/agents.yml', 'project.yaml'];
const allowed = ['agent-result.txt', 'cmd/**', 'tests/**', 'openspec/changes/**', ...extraAllowed];
const allowedYaml = allowed.map(value => `      - "${value}"`).join('\n');
const protectedYaml = protectedPaths.map(value => `      - "${value}"`).join('\n');
const role = `apiVersion: agent-platform.dev/v1alpha1
kind: AgentRole
id: developer
status: enforced-contract
readOnly: false
capabilities:
  requiredModel:
    - "coding"
    - "tool-use"
    - "structured-output"
writeScopes:
  allowed:
${allowedYaml}
  protected:
${protectedYaml}
`;
const policy = `version: 1
runtime:
  kind: opencode
  version: 2.4.1
  isolationProfile: disposable-fixture
workloadRoles:
  planning: developer
  development: developer
  bugfix: developer
protectedPaths:
${protectedPaths.map(value => `  - "${value}"`).join('\n')}
agents:
  developer:
    requiredModel: [coding, tool-use, structured-output]
    allowedPaths:
${allowedYaml}
    protectedPaths:
${protectedYaml}
    readOnly: false
    tools: [read, edit, write, bash, glob, grep, list, todowrite]
    secretRefs: []
    policies:
      work: repository-work-v1
      sandbox: execution-isolation-v1
`;
fs.writeFileSync(outputFile, JSON.stringify({ id, repositoryUrl, credentialRef: 'none', stableBranch: 'main', sourceRevision, agentPolicy: policy, roles: { developer: role } }));
