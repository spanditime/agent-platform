#!/usr/bin/env node
import fs from 'node:fs';
import path from 'node:path';

const args = process.argv.slice(2);
let suite = 'merged';
let thresholdsPath = 'scripts/coverage-thresholds.json';
let writeBaseline = false;
let composeReportPath = '';
const profilePaths = [];
for (let i = 0; i < args.length; i++) {
  const arg = args[i];
  if (arg === '--suite') suite = args[++i];
  else if (arg === '--thresholds') thresholdsPath = args[++i];
  else if (arg === '--profile') profilePaths.push(args[++i]);
  else if (arg === '--compose-report') composeReportPath = args[++i];
  else if (arg === '--write-baseline') writeBaseline = true;
  else if (arg === '--help' || arg === '-h') {
    console.log('usage: check-coverage.mjs --suite unit|postgres|merged --profile <go-coverprofile>... [--thresholds file] [--compose-report file] [--write-baseline]');
    process.exit(0);
  } else {
    console.error(`unknown argument: ${arg}`);
    process.exit(2);
  }
}
if (profilePaths.length === 0) {
  console.error('at least one --profile is required');
  process.exit(2);
}

const modulePrefix = 'github.com/spanditime/agent-platform/';
const blocks = new Map();
for (const profilePath of profilePaths) {
  const text = fs.readFileSync(profilePath, 'utf8');
  for (const rawLine of text.split('\n')) {
    const line = rawLine.trim();
    if (!line || line.startsWith('mode:')) continue;
    const match = /^(.+):(\d+)\.(\d+),(\d+)\.(\d+) (\d+) (\d+)$/.exec(line);
    if (!match) {
      console.error(`malformed coverage profile line in ${profilePath}: ${line}`);
      process.exit(1);
    }
    const key = `${match[1]}:${match[2]}.${match[3]},${match[4]}.${match[5]}`;
    const statements = Number(match[6]);
    const count = Number(match[7]);
    const existing = blocks.get(key);
    if (existing) {
      existing.count += count;
    } else {
      blocks.set(key, { file: match[1], statements, count });
    }
  }
}

const packageStats = new Map();
let totalStatements = 0;
let totalCovered = 0;
for (const block of blocks.values()) {
  let pkg = 'root';
  if (block.file.startsWith(modulePrefix)) {
    const relative = block.file.slice(modulePrefix.length);
    const slash = relative.lastIndexOf('/');
    pkg = slash >= 0 ? relative.slice(0, slash) : '.';
  } else {
    const slash = block.file.lastIndexOf('/');
    pkg = slash >= 0 ? block.file.slice(0, slash) : '.';
  }
  if (!packageStats.has(pkg)) packageStats.set(pkg, { total: 0, covered: 0 });
  const stat = packageStats.get(pkg);
  stat.total += block.statements;
  if (block.count > 0) {
    stat.covered += block.statements;
    totalCovered += block.statements;
  }
  totalStatements += block.statements;
}
const percent = (covered, total) => (total === 0 ? 0 : (covered / total) * 100);
const floor2 = (value) => Math.floor(value * 100) / 100;
const packages = {};
for (const [pkg, stat] of [...packageStats.entries()].sort(([a], [b]) => a.localeCompare(b))) {
  packages[pkg] = {
    statements: stat.total,
    covered: stat.covered,
    percent: percent(stat.covered, stat.total),
  };
}
const totalPercent = percent(totalCovered, totalStatements);

const thresholds = JSON.parse(fs.readFileSync(thresholdsPath, 'utf8'));
if (!thresholds.suites) thresholds.suites = {};
if (!thresholds.suites[suite]) {
  console.error(`suite ${suite} missing from ${thresholdsPath}`);
  process.exit(1);
}
const suiteConfig = thresholds.suites[suite];

console.log(`Coverage suite: ${suite}`);
console.log(`Total: ${totalPercent.toFixed(2)}% (${totalCovered}/${totalStatements} statements)`);
for (const [pkg, stat] of Object.entries(packages)) {
  const floor = suiteConfig.criticalFloors?.[pkg];
  const note = floor !== undefined ? ` [floor ${floor}%]` : '';
  console.log(`  ${pkg}: ${stat.percent.toFixed(2)}% (${stat.covered}/${stat.statements})${note}`);
}

let failed = false;
if (writeBaseline) {
  suiteConfig.baselineTotal = floor2(totalPercent);
  suiteConfig.baselinePackages = {};
  for (const [pkg, stat] of Object.entries(packages)) {
    suiteConfig.baselinePackages[pkg] = floor2(stat.percent);
  }
  fs.writeFileSync(thresholdsPath, JSON.stringify(thresholds, null, 2) + '\n');
  console.log(`Recorded ${suite} baseline total ${suiteConfig.baselineTotal}% in ${thresholdsPath}`);
} else {
  if (typeof suiteConfig.baselineTotal === 'number' && totalPercent < suiteConfig.baselineTotal) {
    console.error(`FAIL: total coverage regression: measured ${totalPercent.toFixed(2)}% < recorded baseline ${suiteConfig.baselineTotal}%`);
    failed = true;
  }
  for (const [pkg, floor] of Object.entries(suiteConfig.criticalFloors ?? {})) {
    const measured = packages[pkg];
    if (!measured) {
      console.error(`FAIL: critical package ${pkg} missing from coverage profile (required ${floor}%)`);
      failed = true;
    } else if (measured.percent < floor) {
      console.error(`FAIL: critical package ${pkg} coverage ${measured.percent.toFixed(2)}% < required ${floor}%`);
      failed = true;
    }
  }
  if (!failed) {
    console.log(`Coverage gate passed (baseline ${suiteConfig.baselineTotal ?? 'unset'}%)`);
  }
}

if (composeReportPath) {
  const scenariosPath = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..', 'tests', 'compose', 'scenarios.json');
  const scenarios = JSON.parse(fs.readFileSync(scenariosPath, 'utf8'));
  const report = JSON.parse(fs.readFileSync(composeReportPath, 'utf8'));
  const profiles = new Set(report.profiles ?? []);
  console.log(`Compose scenarios (status ${report.status}${profiles.size ? `, profiles: ${[...profiles].join(',')}` : ''}):`);
  for (const scenario of scenarios) {
    let status;
    if (report.status === 'failed') status = 'FAILED';
    else if (report.status === 'passed' && profiles.has(scenario.profile)) status = 'PASSED';
    else status = `SKIPPED (${report.reason ?? `profile ${scenario.profile} not enabled`})`;
    console.log(`  [${status}] ${scenario.id} requirements=${scenario.requirements.join(',')} profile=${scenario.profile}`);
    if (report.status === 'failed') failed = true;
  }
} else {
  console.log('Compose scenarios: SKIPPED (Docker Compose suite not requested; run tests/compose/run.sh or --with-compose)');
}

process.exit(failed ? 1 : 0);
