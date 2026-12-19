const placeholder = '<your token>'
const loopback = ['localhost', '127.0.0.1', '[::1]']

export const agents = [
  { id: 'claude-code', label: 'Claude Code' },
  { id: 'codex', label: 'Codex' },
  { id: 'skishes', label: 'Skishes' },
  { id: 'other', label: 'Other' },
]

// Steps to connect one agent. The token is known only right after it is created,
// so later visits show a placeholder in its place.
export function agentGuide(id, url, token) {
  const secret = token || placeholder
  if (id === 'claude-code') return {
    steps: ['Run this command on the computer where you use Claude Code.', 'Start a new session and enter /mcp to check the connection.'],
    code: `claude mcp add --transport http --scope user ddby ${url} --header "Authorization: Bearer ${secret}"`,
  }
  if (id === 'codex') return {
    steps: ['Run these commands on the computer where you use Codex.', 'Add the export line to your shell profile as well, because Codex reads the token each time it starts.'],
    code: `export DDBY_MCP_TOKEN='${secret}'\ncodex mcp add ddby --url ${url} --bearer-token-env-var DDBY_MCP_TOKEN`,
  }
  if (id === 'skishes') return {
    steps: [
      'In Settings → Access, turn on Enable MCP for this host. Turn on Allow local MCP servers too if DDBY is on your own network.',
      'In Settings → People, turn on MCP access for your account.',
      'In Settings → MCP servers, add the address and token above.',
      'In your Skish’s Tools tab, choose the DDBY tools that it can use.',
    ],
  }
  return {
    steps: [
      'Add a remote MCP server that uses Streamable HTTP, with the address above.',
      'Enter the token as a bearer token. If your agent uses a JSON file, start from this example and check its docs for the exact format.',
      'Agents that run in the cloud, such as Claude.ai and ChatGPT on the web, can’t reach an address on your private network.',
    ],
    code: JSON.stringify({ mcpServers: { ddby: { type: 'http', url, headers: { Authorization: `Bearer ${secret}` } } } }, null, 2),
  }
}

export function addressNote({ protocol, hostname }) {
  if (loopback.includes(hostname)) return 'This address works only on this computer. To connect an agent on another one, open DDBY at its network address first.'
  if (protocol === 'http:') return 'This address isn’t encrypted. Use it only over Tailscale or another network that you trust.'
  return ''
}
