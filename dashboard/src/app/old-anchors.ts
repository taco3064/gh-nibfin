/// <reference types="@astrojs/starlight" />
/// <reference types="astro/client" />
// Old section anchors of the pages that were split into child pages, mapped to
// where each section is now. A #fragment is never sent to the server, so a
// redirect cannot move it. This route middleware adds a small script to each
// old page that sends the visitor to the new page and section when the old
// anchor names a section that is no longer on the page. An anchor that is still
// on the page is left alone. Only anchors that left their page are listed; a
// later rewrite that puts one back makes the script skip it. The anchor of a
// section that was removed from a page is listed the same way and forwards to
// the fitting section, which can be on the same page. A heading whose step
// number changed is listed the same way.
//
// A value is the new page's slug, followed by #id when the section's heading
// kept an id there. A section that became a whole page has no id. The Home
// page's slug, like its route id, is empty.
import { defineRouteMiddleware } from '@astrojs/starlight/route-data'

export const oldAnchors: Record<string, Record<string, string>> = {
  '': {
    'what-nibfin-guarantees': '#why-it-does-not-run-away',
    'what-nibfin-is': '#three-steps',
    'from-issue-to-merge': 'how-it-works',
  },
  'setup/repository-settings': {
    'moving-from-nibfinjson': 'setup/repository-settings#nibfinsettingsjson',
    'containerfile-support': 'setup/repository-settings#the-containerfile',
  },
  'quick-start': {
    '1-install': 'quick-start#4-add-a-station',
    '3-add-a-station': 'quick-start#4-add-a-station',
    '4-log-in': 'quick-start#4-add-a-station',
    '4-prepare-the-repository': 'quick-start#3-prepare-the-repository',
    '5-prepare-the-repository': 'quick-start#3-prepare-the-repository',
    '6-let-only-collaborators-open-issues': 'quick-start#5-let-only-collaborators-open-issues',
    '6-run-the-first-issue': 'quick-start#run-the-first-issue',
    '7-run-the-first-issue': 'quick-start#run-the-first-issue',
  },
  setup: {
    stations: 'setup/stations',
    'adding-a-station': 'setup/stations#adding-a-station',
    'concurrent-jobs-and-the-resource-budget': 'setup/stations#concurrent-jobs-and-the-resource-budget',
    'what-more-concurrent-jobs-cost': 'setup/stations#what-more-concurrent-jobs-cost',
    'verification-jobs': 'setup/stations#verification-jobs',
    'always-on': 'setup/stations#always-on',
    'removing-a-provider': 'setup/stations#removing-a-provider',
    'offline-stations': 'setup/stations#offline-stations',
    'choosing-a-stations-model': 'setup/stations#choosing-a-stations-model',
    'the-claude-login-and-connectors': 'how-it-works/security#the-claude-login-and-connectors',
    'what-a-job-loads': 'how-it-works/security#what-a-job-loads',
    'pointing-the-agent-at-your-specification': 'how-it-works/security#pointing-the-agent-at-your-specification',
    'limiting-connectors': 'how-it-works/security#what-a-job-loads',
    'what-keeps-or-removes-these-settings': 'how-it-works/security#the-claude-login-and-connectors',
    collaborators: 'setup/teams-and-hosting#collaborators',
    joining: 'setup/teams-and-hosting#joining',
    'withdrawing-access': 'setup/teams-and-hosting#withdrawing-access',
    hosting: 'setup/teams-and-hosting#hosting',
    'for-the-installations-admin': 'setup/teams-and-hosting#for-the-installations-admin',
    'for-the-hosting-operator': 'setup/teams-and-hosting#for-the-hosting-operator',
    'working-with-several-people': 'how-it-works/issues-and-labels#working-with-several-people',
    'who-gets-the-job': 'how-it-works/issues-and-labels#who-gets-the-job',
    'consent-before-work-starts': 'how-it-works/issues-and-labels#consent-before-work-starts',
    'default-branch-protection': 'setup/repository-settings#default-branch-protection',
    'required-reviews': 'setup/repository-settings#required-reviews',
    dashboard: 'setup/dashboard',
    person: 'setup/dashboard#person',
    repositories: 'setup/dashboard#repositories',
    station: 'setup/dashboard#station',
    operations: 'setup/dashboard#operations',
    nibfinsettingsjson: 'setup/repository-settings#nibfinsettingsjson',
    tools: 'setup/repository-settings#tools',
    skills: 'setup/repository-settings#skills',
    models: 'setup/repository-settings#models',
    offlinerequeueminutes: 'setup/repository-settings#offlinerequeueminutes',
    checks: 'setup/repository-settings#checks',
    verify: 'setup/repository-settings#verify',
    waitforci: 'setup/repository-settings#waitforci',
    'protected-paths': 'setup/repository-settings#protected-paths',
    'job-environment': 'setup/repository-settings#job-environment',
    'what-is-built-in': 'setup/repository-settings#what-is-built-in',
    'the-containerfile': 'setup/repository-settings#the-containerfile',
    'building-and-caching': 'setup/repository-settings#building-and-caching',
    'which-work-uses-it': 'setup/repository-settings#which-work-uses-it',
    'when-the-build-fails': 'setup/repository-settings#when-the-build-fails',
    'not-supported': 'setup/repository-settings#not-supported',
    examples: 'setup/repository-settings#examples',
  },
  'how-it-works': {
    'the-stages': 'how-it-works/stages#the-stages',
    'the-verification-line': 'how-it-works/verification',
    'why-verify-after-the-merge': 'how-it-works/verification#why-verify-after-the-merge',
    'how-the-line-runs': 'how-it-works/verification#how-the-line-runs',
    'who-gets-the-fix': 'how-it-works/verification#who-gets-the-fix',
    'traditional-mode': 'how-it-works/stages#traditional-mode',
    'labels-and-states': 'how-it-works/issues-and-labels#labels-and-states',
    'pending-and-pause': 'how-it-works/issues-and-labels#pending-and-pause',
    'automatic-and-manual-issues': 'how-it-works/issues-and-labels#automatic-and-manual-issues',
    'token-usage': 'how-it-works/stages#token-usage',
    architecture: 'how-it-works/security#architecture',
    security: 'how-it-works/security#security',
  },
  'how-it-works/security': {
    'limiting-connectors': 'how-it-works/security#what-a-job-loads',
    'what-keeps-or-removes-these-settings': 'how-it-works/security#the-claude-login-and-connectors',
  },
  'how-it-works/verification': {
    'codeql-alerts-become-requests': 'extended-uses#codeql-alerts',
  },
  mcp: {
    'sign-in': 'mcp/connect#sign-in',
    'add-the-connector-in-claude': 'mcp/connect#add-the-connector-in-claude',
    'install-the-claude-code-plugin': 'mcp/connect#install-the-claude-code-plugin',
    'only-on-your-own-machine': 'mcp/connect#only-on-your-own-machine',
    'station-commands-from-mcp': 'mcp/connect#station-commands-from-mcp',
    'permissions-for-init': 'mcp/connect#permissions-for-init',
    'start-work-a-request-or-a-chat-plan': 'mcp/plan-work#start-work-a-request-or-a-chat-plan',
    'plan-and-publish-work-in-a-chat': 'mcp/plan-work#plan-and-publish-work-in-a-chat',
    'who-can-publish': 'mcp/plan-work#who-can-publish',
    'claude-codes-plan-file': 'mcp/plan-work#claude-codes-plan-file',
    'code-stays-in-the-chat': 'mcp/plan-work#code-stays-in-the-chat',
    tools: 'mcp/tools#all-tools',
    'where-a-proposal-can-live': 'mcp/proposals#where-a-proposal-can-live',
    'edit-the-proposal-only-through-mcp': 'mcp/proposals#edit-the-proposal-only-through-mcp',
    'privacy-of-a-proposal-in-the-worker': 'mcp/proposals#privacy-of-a-proposal-in-the-worker',
    'notifications-to-your-repositories': 'mcp/plan-work#notifications-to-your-repositories',
  },
  'extended-uses': {
    'specification-sync': 'mcp/proposals#state-the-impact-on-every-repository',
    'from-a-worker-proposal': 'mcp/plan-work#notifications-to-your-repositories',
    'from-notion': 'mcp/proposals#where-a-proposal-can-live',
  },
  'mcp/plan-work': {
    'what-to-say': 'mcp/tools#what-to-say',
    tools: 'mcp/tools#all-tools',
    'say-views': 'mcp/tools#say-views',
    'say-issues': 'mcp/tools#say-issues',
    'say-planning': 'mcp/tools#say-planning',
    'say-docs': 'mcp/tools#say-docs',
    'say-usage': 'mcp/tools#say-usage',
    'say-quality': 'mcp/tools#say-quality',
    'say-proposals': 'mcp/tools#say-proposals',
    'say-account': 'mcp/tools#say-account',
    'say-stations': 'mcp/tools#say-stations',
    'say-plugin': 'mcp/tools#say-plugin',
  },
}

// forward is the page script: on load and on hashchange, when the URL's
// fragment is an old anchor that has no element on this page, it replaces the
// location with the new page and section under the site's base path.
function forward(map: Record<string, string>, base: string): string {
  return `(function () {
  var map = ${JSON.stringify(map)};
  var base = ${JSON.stringify(base)};
  function go() {
    var id;
    try { id = decodeURIComponent(location.hash.slice(1)); } catch (e) { return; }
    if (!id || !Object.prototype.hasOwnProperty.call(map, id) || document.getElementById(id)) return;
    var target = map[id].split('#');
    location.replace(base + (target[0] ? target[0] + '/' : '') + (target[1] ? '#' + target[1] : ''));
  }
  document.addEventListener('DOMContentLoaded', go);
  addEventListener('hashchange', go);
})();`
}

export const onRequest = defineRouteMiddleware((context) => {
  const route = context.locals.starlightRoute
  const map = oldAnchors[route.id]
  if (!map) return
  route.head.push({ tag: 'script', content: forward(map, import.meta.env.BASE_URL) })
})
