// The two public listings of Nibfin that the website links to. Change a URL
// here: no other file repeats it.

// The Nibfin MCP plugin's page in the Claude plugin directory.
export const pluginDirectoryUrl =
  'https://claude.ai/customize/plugins/id/9d673008-814c-47be-8563-b7cfa7d05827%40anthropic-plugin-directory?via=directory'

// The Nibfin App's listing on GitHub Marketplace.
export const marketplaceUrl = 'https://github.com/marketplace/nibfin'

// Both listings as Home hero buttons, in the parsed form of Starlight's hero
// actions. They are outline buttons, so Quick start stays the one filled button.
export const storeHeroActions = [
  ['Claude plugin directory', pluginDirectoryUrl],
  ['GitHub Marketplace', marketplaceUrl],
].map(([text, link]) => ({ text, link, variant: 'secondary' as const, icon: { type: 'icon' as const, name: 'external' as const } }))
