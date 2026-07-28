#!/usr/bin/env node
'use strict';
/**
 * OpenClaw Ralleh Memory search adapter.
 *
 * Drop this into an OpenClaw workspace as scripts/memory/mem-search.js, or call it
 * from your existing memory_search fallback path. It uses rmemctl so auth,
 * citations, governance filters, and pagination stay consistent with Ralleh Memory.
 */

const { spawnSync } = require('child_process');

const RMEMCTL = process.env.RMEMCTL_BIN || 'rmemctl';
const RALLEH_MEMORY_CONFIG = process.env.RALLEH_MEMORY_CONFIG || './rmem.yaml';
const args = process.argv.slice(2);

function flag(name, fallback = '') {
  const i = args.indexOf(`--${name}`);
  return i >= 0 ? args[i + 1] : fallback;
}
function has(name) { return args.includes(`--${name}`); }

const query = args.filter((arg, i) => {
  if (arg.startsWith('--')) return false;
  const prev = args[i - 1];
  return !['--limit', '--min-score', '--min-confidence', '--status', '--cursor'].includes(prev);
}).join(' ').trim();

if (!query) {
  console.error('Usage: mem-search-rmem.js "query" [--limit N] [--min-confidence N] [--json]');
  process.exit(2);
}

const ctlArgs = [
  'search',
  '--config', RALLEH_MEMORY_CONFIG,
  '--q', query,
  '--limit', flag('limit', '5'),
  '--status', flag('status', 'accepted'),
  '--min-confidence', flag('min-confidence', flag('min-score', '0')),
];
if (flag('cursor')) ctlArgs.push('--cursor', flag('cursor'));
if (has('include-events')) ctlArgs.push('--include-events');

const res = spawnSync(RMEMCTL, ctlArgs, { encoding: 'utf8', maxBuffer: 20 * 1024 * 1024 });
if (res.stdout) process.stdout.write(res.stdout);
if (res.stderr) process.stderr.write(res.stderr);
process.exit(res.status ?? 1);
