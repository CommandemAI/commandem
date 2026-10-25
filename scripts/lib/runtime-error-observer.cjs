'use strict';

const METHODS = new Set(['Log.entryAdded', 'Runtime.exceptionThrown', 'Runtime.consoleAPICalled']);
const SOURCES = new Set(['xml', 'javascript', 'network', 'storage', 'appcache', 'rendering', 'security',
  'deprecation', 'worker', 'violation', 'intervention', 'recommendation', 'other']);
const LEVELS = new Set(['verbose', 'info', 'warning', 'error']);
const PHASES = new Set(['startup', 'navigation', 'inspection', 'cleanup']);
// A deliberately closed vocabulary. An unlisted or ambiguous token is unknown.
const NET_ERRORS = new Set(['ERR_ABORTED', 'ERR_FAILED', 'ERR_FILE_NOT_FOUND', 'ERR_BLOCKED_BY_CLIENT',
  'ERR_BLOCKED_BY_RESPONSE', 'ERR_CONNECTION_CLOSED', 'ERR_CONNECTION_RESET', 'ERR_CONNECTION_REFUSED',
  'ERR_CONNECTION_TIMED_OUT', 'ERR_TIMED_OUT', 'ERR_NAME_NOT_RESOLVED', 'ERR_INTERNET_DISCONNECTED',
  'ERR_ADDRESS_UNREACHABLE', 'ERR_NETWORK_CHANGED', 'ERR_EMPTY_RESPONSE', 'ERR_TOO_MANY_REDIRECTS',
  'ERR_INVALID_REDIRECT', 'ERR_UNSAFE_REDIRECT', 'ERR_CERT_AUTHORITY_INVALID', 'ERR_CERT_COMMON_NAME_INVALID',
  'ERR_CERT_DATE_INVALID', 'ERR_SSL_PROTOCOL_ERROR', 'ERR_HTTP_RESPONSE_CODE_FAILURE']);
const ASSET_KINDS = [['script', /\.(?:js|mjs)$/i], ['style', /\.css$/i],
  ['icon', /\.ico$/i], ['image', /\.(?:png|jpe?g|gif|svg|webp|avif)$/i],
  ['font', /\.(?:woff2?|ttf|otf)$/i], ['source_map', /\.map$/i]];

function parsedUrl(value) {
  if (typeof value !== 'string' || value.length > 2048) return null;
  try {
    const url = new URL(value);
    return ['http:', 'https:'].includes(url.protocol) && !url.username && !url.password ? url : null;
  } catch { return null; }
}
function enumValue(allowed, value) { return allowed.has(value) ? value : 'unknown'; }
function netError(text) {
  if (typeof text !== 'string' || text.length > 4096) return 'unknown';
  const tokens = [...text.matchAll(/\bnet::(ERR_[A-Z0-9_]+)\b/g)].map(match => match[1]);
  const unique = new Set(tokens);
  return unique.size === 1 && NET_ERRORS.has(tokens[0]) ? tokens[0] : 'unknown';
}
function httpStatus(text) {
  if (typeof text !== 'string' || text.length > 4096) return null;
  const tokens = [...text.matchAll(/\bserver responded with a status of ([^\s]+)/g)].map(match => match[1]);
  return tokens.length === 1 && /^[1-5][0-9]{2}$/.test(tokens[0]) ? Number(tokens[0]) : null;
}

function createRuntimeErrorObserver({baseUrl, declaredPageUrls = []}) {
  const base = parsedUrl(baseUrl);
  if (!base || !Array.isArray(declaredPageUrls)) throw Error('invalid_error_observer_policy');
  const declaredPages = new Set();
  for (const value of declaredPageUrls) {
    const url = parsedUrl(value);
    if (!url || url.origin !== base.origin) throw Error('invalid_error_observer_policy');
    declaredPages.add(url.href);
  }
  let totalSeen = 0;
  const facts = [];
  function urlFacts(value) {
    const url = parsedUrl(value);
    if (!url) return {urlCategory: 'unknown', assetKind: 'unknown', sameOriginFaviconIco: false};
    const assetKind = ASSET_KINDS.find(([, suffix]) => suffix.test(url.pathname))?.[0] || 'other';
    return {urlCategory: url.origin !== base.origin ? 'other' : declaredPages.has(url.href) ? 'declared_page' :
      assetKind === 'other' ? 'other' : 'asset', assetKind,
      sameOriginFaviconIco: url.origin === base.origin && url.href === base.origin + '/favicon.ico'};
  }
  return {
    // Call only alongside the caller's unchanged error collector. No filtering.
    record(message, {phase} = {}) {
      totalSeen++;
      if (facts.length === 64) return;
      const method = enumValue(METHODS, message?.method);
      const entry = method === 'Log.entryAdded' ? message?.params?.entry : null;
      facts.push({order: totalSeen, method,
        source: enumValue(SOURCES, entry?.source),
        level: entry ? enumValue(LEVELS, entry.level) : method === 'Runtime.exceptionThrown' ||
          method === 'Runtime.consoleAPICalled' && message?.params?.type === 'error' ? 'error' : 'unknown',
        netError: netError(entry?.text), httpStatus: httpStatus(entry?.text), ...urlFacts(entry?.url),
        phase: enumValue(PHASES, phase)});
    },
    snapshot() {
      return {totalSeen, retained: facts.length, dropped: totalSeen - facts.length,
        truncated: totalSeen > facts.length, facts: facts.map(fact => ({...fact}))};
    },
    reset() { totalSeen = 0; facts.length = 0; }
  };
}

module.exports = {createRuntimeErrorObserver};
