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
  if (!Array.isArray(command) || command[0] !== 'task' || command[1] !== `validate:${key}`) fail(`project.yaml validation.${key}: invalid command`);
}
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
function collectRequirementIds(dir) {
  if (!fs.existsSync(dir)) return;
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (!entry.isDirectory()) continue;
    const child = path.join(dir, entry.name);
    const spec = path.join(child, 'spec.md');
    if (fs.existsSync(spec)) {
      for (const match of fs.readFileSync(spec, 'utf8').matchAll(/^### Requirement: (REQ-[A-Z]+-\d{3})\b/gm)) {
        if (requirementIds.has(match[1])) fail(`OpenSpec: duplicate requirement ${match[1]}`);
        requirementIds.add(match[1]);
      }
    } else {
      collectRequirementIds(child);
    }
  }
}
collectRequirementIds('openspec/specs');
const changeNumbers = new Set();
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
  collectRequirementIds(path.join('openspec/changes', entry.name, 'specs'));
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
