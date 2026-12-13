// contractVersion is the version of the contract between this view and the
// Nibfin Worker's MCP tools: the tool names, the argument names and the
// result fields that mcpSource relies on. The build writes it into the file's
// head as <meta name="nibfin-mcp-app-contract" content="…"> (vite.config.ts),
// and the Worker serves the file only when its own tools speak the same
// version.
//
// Raise it whenever a tool name, an argument or a result field that mcpSource
// reads changes in a way an older Worker or an older view would read wrongly.
// It is a positive integer. Version 2 covers view_delivered's arguments and
// result fields.
export const contractVersion = 2
