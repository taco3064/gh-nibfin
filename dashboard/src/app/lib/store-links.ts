// The public listings of Nibfin that the website links to. Change a URL here:
// no other file of the website repeats it.

// The Nibfin connector's page in the Claude connector directory.
export const connectorDirectoryUrl = 'https://claude.ai/directory/nibfin'

// The Nibfin MCP plugin's page in the Claude plugin directory. Only the plugin
// install on Connect links it.
export const pluginDirectoryUrl =
  'https://claude.ai/customize/plugins/id/9d673008-814c-47be-8563-b7cfa7d05827%40anthropic-plugin-directory?via=directory'

// The Nibfin App's listing on GitHub Marketplace.
export const marketplaceUrl = 'https://github.com/marketplace/nibfin'

// The two listings Home shows under its hero: the short label on the badge and
// the full name of the listing.
export const storeListings = [
  { label: 'Claude', name: 'Claude connector directory', url: connectorDirectoryUrl },
  { label: 'GitHub', name: 'GitHub Marketplace', url: marketplaceUrl },
]
