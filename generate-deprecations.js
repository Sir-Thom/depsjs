#!/usr/bin/env node
const ALL_JSON_URL = 'https://nodejs.org/api/all.json';

function cleanPath(path) {
  return path.filter(segment => {
    // Remove documentation noise but keep 'Type' and 'Legacy' if they are part of API
    const noise = ['_api', 'node:'];
    return !noise.some(n => segment.includes(n));
  });
}

function normalizeModuleName(name) {
  // Strip 'node:' prefix
  return name.replace(/^node:/, '');
}

function processItem(item, path, rulesMap) {
  if (!item || typeof item !== 'object') return;
  
  const isDeprecated = item.meta?.deprecated || (item.desc && /\bdeprecated\b/i.test(item.desc));
  if (!isDeprecated) return;

  const cleanedPath = cleanPath(path);
  let fullName = [...cleanedPath.map(normalizeModuleName), item.name].join('.');
  
  // Remove duplicate consecutive segments (e.g., "url.url.parse" -> "url.parse")
  fullName = fullName.split('.').filter((v, i, a) => i === 0 || v !== a[i-1]).join('.');

  let version = "0.0.0";
  let message = item.desc || '';
  let removedIn = null;

  const dep = item.meta?.deprecated;
  if (typeof dep === 'string') {
    version = dep;
  } else if (Array.isArray(dep)) {
    version = dep[0];
    message = dep[1] || message;
  } else if (dep && typeof dep === 'object') {
    version = dep.version || version;
    message = dep.desc || message;
    removedIn = dep.removed || null;
  }

  if (!item.name) return;

  // Extract removed version from message if not in meta
  if (!removedIn && message) {
    const match = message.match(/removed in (?:v?)(\d+\.\d+\.\d+)/i);
    if (match) removedIn = match[1];
  }

  const key = `${fullName}:${version}`;
  if (!rulesMap.has(key)) {
    rulesMap.set(key, {
      pattern: fullName,
      deprecatedSince: version.replace(/^v/, ''),
      removedIn: removedIn ? removedIn.replace(/^v/, '') : undefined,
      message: (message || `Deprecated API: ${fullName}`).replace(/<[^>]*>?/gm, '').trim().slice(0, 300)
    });
  }
}

function traverse(obj, path, rulesMap) {
  if (!obj || typeof obj !== 'object') return;

  const containers = ['methods', 'classes', 'properties', 'modules', 'vars', 'signatures'];
  
  containers.forEach(container => {
    if (Array.isArray(obj[container])) {
      obj[container].forEach(item => {
        if (container === 'modules' || container === 'classes') {
          traverse(item, [...path, item.name || ''], rulesMap);
        } else {
          processItem(item, path, rulesMap);
        }
      });
    }
  });
}

async function main() {
  try {
    const res = await fetch(ALL_JSON_URL);
    const data = await res.json();
    const rulesMap = new Map();

    const modules = data.modules || [];
    modules.forEach(mod => traverse(mod, [mod.name], rulesMap));

    const rules = Array.from(rulesMap.values());
    // Sort by pattern for consistency
    rules.sort((a, b) => a.pattern.localeCompare(b.pattern));
    console.log(JSON.stringify(rules, null, 2));
  } catch (err) {
    console.error(err);
    process.exit(1);
  }
}

main();