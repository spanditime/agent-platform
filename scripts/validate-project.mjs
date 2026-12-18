#!/usr/bin/env node
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';

const errors = [];
const fail = message => errors.push(message);
const yaml = file => {
  try { return JSON.parse(execFileSync('yq', ['-o=json', '.', file], { encoding: 'utf8' })); }
  catch (error) { fail(`${file}: invalid YAML (${error.message})`); return {}; }
};
const exists = (value, label) => {
  if (typeof value !== 'string' || value.startsWith('/') || value.includes('..') || !fs.existsSync(value)) fail(`${label}: missing or non-portable path ${value}`);
};
const unique = (values, label) => {
  if (new Set(values).size !== values.length) fail(`${label}: duplicate identifier`);
};

const manifest = yaml('project.yaml');
if (manifest.apiVersion !== 'platform/v1alpha1' || manifest.kind !== 'Project') fail('project.yaml: unexpected manifest version or kind');
if (manifest.metadata?.id !== 'agent-platform') fail('project.yaml: unstable project id');
if (manifest.repository?.stableBranch !== 'main') fail('project.yaml: stable branch differs from declared contract');
for (const [key, value] of Object.entries(manifest.knowledge ?? {})) {
  if (key !== 'specificationProvider') exists(value, `project.yaml knowledge.${key}`);
}
exists(manifest.developmentEnvironment?.flake, 'project.yaml developmentEnvironment.flake');
exists(manifest.agents?.roles, 'project.yaml agents.roles');
if (manifest.agents?.config) exists(manifest.agents.config, 'project.yaml agents.config');
for (const skillPath of manifest.agents?.skills ?? []) exists(skillPath, 'project.yaml agents.skills');
for (const [key, value] of Object.entries(manifest.governance ?? {})) exists(value, `project.yaml governance.${key}`);
if (manifest.knowledge?.specificationProvider !== 'openspec') fail('project.yaml: OpenSpec provider required');
if (manifest.developmentEnvironment?.provider !== 'nix-flake') fail('project.yaml: Nix flake provider required');
for (const [key, command] of Object.entries(manifest.validation ?? {})) {
  if (['preCommit', 'beforeScripts', 'before_scripts'].includes(key)) {
    const commands = Array.isArray(command) && command.length && Array.isArray(command[0]) ? command : [command];
    if (!commands.length || commands.some(c => !Array.isArray(c) || c.length < 2 || c.some(arg => typeof arg !== 'string' || arg.length === 0))) fail(`project.yaml validation.${key}: invalid pre-commit command list`);
    continue;
  }
  if (!Array.isArray(command) || command[0] !== 'task' || command[1] !== `validate:${key}`) fail(`project.yaml validation.${key}: invalid command`);
}
if (manifest.execution?.maxFixAttempts !== undefined && (!Number.isInteger(manifest.execution.maxFixAttempts) || manifest.execution.maxFixAttempts < 0 || manifest.execution.maxFixAttempts > 100)) fail('project.yaml execution.maxFixAttempts: must be an integer between 0 and 100');
const manifestText = fs.readFileSync('project.yaml', 'utf8');
if (/\b(password|secret|token|credential|repositoryUrl|endpoint)\s*:/i.test(manifestText)) fail('project.yaml: installation-specific credential or endpoint key');

const roadmap = yaml('docs/product/roadmap.yaml');
const goals = yaml('docs/product/goals.yaml').goals ?? [];
const goalIds = goals.map(goal => goal.id);
unique(goalIds, 'goals');
const milestones = roadmap.milestones ?? [];
const milestoneIds = milestones.map(m => m.id);
unique(milestoneIds, 'roadmap milestones');
if (!milestoneIds.includes(roadmap.currentMilestone)) fail('roadmap: unknown current milestone');
for (const [index, m] of milestones.entries()) {
  if (m.id !== `M${index}`) fail(`roadmap: milestone order/ID mismatch at ${index}`);
  if (!m.objective || !m.status || !m.targetCapabilities?.length || !m.acceptanceCriteria?.length) fail(`roadmap ${m.id}: incomplete record`);
  for (const dep of m.dependsOn ?? []) if (!milestoneIds.slice(0, index).includes(dep)) fail(`roadmap ${m.id}: missing or forward dependency ${dep}`);
  for (const goal of m.goalRefs ?? []) if (!goalIds.includes(goal)) fail(`roadmap ${m.id}: unknown goal ${goal}`);
  for (const ref of m.sourceRefs ?? []) exists(ref, `roadmap ${m.id} sourceRef`);
  for (const ref of m.changeRefs ?? []) exists(ref, `roadmap ${m.id} changeRef`);
}
const requirementIds = new Set();
function collectRequirementIds(dir, { allowExisting = false, seen = new Set() } = {}) {
  if (!fs.existsSync(dir)) return;
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (!entry.isDirectory()) continue;
    const child = path.join(dir, entry.name);
    const spec = path.join(child, 'spec.md');
    if (fs.existsSync(spec)) {
      for (const match of fs.readFileSync(spec, 'utf8').matchAll(/^### Requirement: (REQ-[A-Z]+-\d{3})\b/gm)) {
        const id = match[1];
        if (seen.has(id)) fail(`OpenSpec: duplicate requirement ${id}`);
        if (requirementIds.has(id) && !allowExisting) fail(`OpenSpec: duplicate requirement ${id}`);
        seen.add(id);
        requirementIds.add(id);
      }
    } else {
      collectRequirementIds(child, { allowExisting, seen });
    }
  }
}
collectRequirementIds('openspec/specs');
const changeNumbers = new Set();
const changeRequirementIds = new Set();
for (const entry of fs.readdirSync('openspec/changes', { withFileTypes: true })) {
  if (!entry.isDirectory() || entry.name === 'archive') continue;
  const match = entry.name.match(/^(\d{2}[a-z]?)-[a-z0-9]+(?:-[a-z0-9]+)*$/);
  if (!match) {
    fail(`OpenSpec change ${entry.name}: active iterations must be numbered NN-kebab-case or NNa-kebab-case`);
  } else if (changeNumbers.has(match[1])) {
    fail(`OpenSpec change ${entry.name}: duplicate iteration number ${match[1]}`);
  } else {
    changeNumbers.add(match[1]);
  }
  // Active delta specs may repeat an existing requirement ID when modifying or
  // removing accepted behavior; they may not introduce duplicate new IDs.
  collectRequirementIds(path.join('openspec/changes', entry.name, 'specs'), { allowExisting: true, seen: changeRequirementIds });
}
for (const milestone of milestones) for (const id of milestone.requirementIds ?? []) {
  if (!requirementIds.has(id)) fail(`roadmap ${milestone.id}: unknown requirement ${id}`);
}
const backlog = yaml('docs/knowledge/skill-backlog.yaml');
const skillIds = (backlog.skills ?? []).map(s => s.id);
unique(skillIds, 'skill backlog');
for (const skill of backlog.skills ?? []) if (!skill.activation || !skill.expectedOutcome || skill.status !== 'planned') fail(`skill ${skill.id}: incomplete planned record`);
const roleDir = '.agents/roles';
const roleFiles = fs.readdirSync(roleDir).filter(name => name.endsWith('.yaml'));
if (roleFiles.length !== 11) fail(`roles: expected 11 role definitions, found ${roleFiles.length}`);
const roleIds = [];
for (const name of roleFiles) {
  const role = yaml(path.join(roleDir, name)); roleIds.push(role.id);
  if (role.id !== name.replace(/\.yaml$/, '')) fail(`${name}: role ID does not match file`);
  for (const key of ['purpose','responsibilities','expectedInputs','expectedOutputs','requiredProjectContext','permittedOperations','prohibitedOperations','approvalBoundaries','completionCriteria','escalationConditions']) if (!role[key] || (Array.isArray(role[key]) && !role[key].length)) fail(`${name}: missing ${key}`);
  for (const id of role.relevantSkills?.available ?? []) if (!fs.existsSync(`.agents/skills/${id}/SKILL.md`)) fail(`${name}: unavailable skill ${id}`);
  for (const id of role.relevantSkills?.planned ?? []) if (!skillIds.includes(id)) fail(`${name}: unlisted planned skill ${id}`);
}
unique(roleIds, 'role IDs');

const capabilityVocabulary = new Set(['coding','planning','review','tool-use','structured-output','vision','long-context']);
const validScope = value => typeof value === 'string' && value.length > 0 && !value.startsWith('/') && !value.includes('\\') && !value.includes('//') && !/[<>]/.test(value) && !value.split('/').includes('..');
const checkRoleScopes = (role, label) => {
  if (!role.capabilities || !Array.isArray(role.capabilities.requiredModel) || !role.capabilities.requiredModel.length) fail(label + ': missing capabilities.requiredModel');
  for (const capability of role.capabilities?.requiredModel ?? []) if (!capabilityVocabulary.has(capability)) fail(label + ': unknown capability ' + capability);
  if (!role.writeScopes || !Array.isArray(role.writeScopes.allowed)) fail(label + ': missing writeScopes.allowed');
  if (!role.writeScopes || !Array.isArray(role.writeScopes.protected) || !role.writeScopes.protected.length) fail(label + ': missing writeScopes.protected');
  for (const scope of [...(role.writeScopes?.allowed ?? []), ...(role.writeScopes?.protected ?? [])]) if (!validScope(scope)) fail(label + ': invalid path scope ' + scope);
  if (role.readOnly && (role.writeScopes?.allowed ?? []).length) fail(label + ': read-only role must not declare allowed scopes');
  if (!role.readOnly && !(role.writeScopes?.allowed ?? []).length) fail(label + ': non-read-only role must declare allowed write scopes');
};
for (const name of roleFiles) {
  const role = yaml(path.join(roleDir, name));
  checkRoleScopes(role, name);
}
const configuredPolicy = manifest.agents?.config;
if (configuredPolicy) {
  const agentPolicy = yaml(configuredPolicy);
  if (agentPolicy.version !== 1) fail(configuredPolicy + ': version must be 1');
  if (agentPolicy.runtime?.kind !== 'opencode') fail(configuredPolicy + ': runtime.kind must be opencode');
  if (!/^[0-9]+\.[0-9]+\.[0-9]+$/.test(agentPolicy.runtime?.version ?? '')) fail(configuredPolicy + ': runtime.version must be pinned');
  if (agentPolicy.runtime?.isolationProfile !== undefined) fail(configuredPolicy + ': runtime isolation profile must be declared in project.yaml execution.sandbox, not agent policy');
  if (agentPolicy.protectedPaths !== undefined) {
    if (!Array.isArray(agentPolicy.protectedPaths) || !agentPolicy.protectedPaths.length) fail(configuredPolicy + ': protectedPaths must be a non-empty array when declared');
    for (const scope of agentPolicy.protectedPaths ?? []) if (!validScope(scope)) fail(configuredPolicy + ': invalid protected path ' + scope);
  }
  const configuredAgents = agentPolicy.agents ?? {};
  for (const roleId of roleIds) if (!configuredAgents[roleId]) fail(configuredPolicy + ': missing agent configuration for role ' + roleId);
  for (const [roleId, agent] of Object.entries(configuredAgents)) {
    const label = configuredPolicy + ' agents.' + roleId;
    if (!roleIds.includes(roleId)) fail(label + ': unknown role');
    for (const duplicate of ['requiredModel', 'allowedPaths', 'protectedPaths', 'readOnly']) {
      if (duplicate in agent) fail(label + ': duplicate role field ' + duplicate + ' belongs in .agents/roles/' + roleId + '.yaml');
    }
    if (!Array.isArray(agent.tools) || !agent.tools.length) fail(label + ': missing tools');
    if (!Array.isArray(agent.secretRefs)) fail(label + ': missing secretRefs');
    if (!agent.policies?.work || !agent.policies?.sandbox) fail(label + ': missing work/sandbox policy');
  }
  for (const [kind, roleId] of Object.entries(agentPolicy.workloadRoles ?? {})) {
    if (!['planning','development','bugfix'].includes(kind)) fail(configuredPolicy + ': unknown workload kind ' + kind);
    if (!(agentPolicy.agents ?? {})[roleId]) fail(configuredPolicy + ': workload role not configured: ' + roleId);
  }
}
for (const file of ['docs/governance/policy.yaml','docs/governance/audit-policy.yaml','docs/governance/improvement-policy.yaml','docs/product/goals.yaml']) yaml(file);
const policy = yaml('docs/governance/policy.yaml');
unique((policy.rules ?? []).map(rule => rule.id), 'governance rules');
for (const rule of policy.rules ?? []) if (!rule.requirement || !rule.currentEnforcement || !rule.futureEnforcement) fail(`governance ${rule.id}: incomplete enforcement status`);
for (const entry of fs.readdirSync('openspec/changes', { withFileTypes: true })) {
  if (!entry.isDirectory() || entry.name === 'archive') continue;
  const changeDir = path.join('openspec/changes', entry.name);
  const tasksFile = path.join(changeDir, 'tasks.md');
  if (!fs.existsSync(tasksFile) || !/^- \[x\] /gim.test(fs.readFileSync(tasksFile, 'utf8'))) continue;
  const changelogFile = path.join(changeDir, 'changelog.md');
  if (!fs.existsSync(changelogFile) || !fs.readFileSync(changelogFile, 'utf8').trim()) fail(`${changeDir}: completed tasks require a nonempty changelog.md`);
}
function walkMarkdown(dir) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === '.git') continue;
    const file = path.join(dir, entry.name);
    if (entry.isDirectory()) walkMarkdown(file);
    else if (file.endsWith('.md')) {
      const body = fs.readFileSync(file, 'utf8');
      for (const match of body.matchAll(/\]\(([^)#]+)(?:#[^)]*)?\)/g)) {
        const target = match[1];
        if (!target.includes('://') && !fs.existsSync(path.resolve(path.dirname(file), target))) fail(`${file}: broken link ${target}`);
      }
    }
  }
}
walkMarkdown('.');

if (errors.length) { for (const error of errors) console.error(`FAIL ${error}`); process.exit(1); }
console.log(`Project contract valid: ${milestones.length} milestones, ${roleFiles.length} roles, ${skillIds.length} planned skills`);
