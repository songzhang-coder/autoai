import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js'
import { StdioServerTransport } from '@modelcontextprotocol/sdk/server/stdio.js'

const server = new McpServer(
  { name: 'notify-probe', version: '0.0.1' },
  {
    capabilities: {
      experimental: { 'claude/channel': {} },
      tools: {},
    },
  },
)
const transport = new StdioServerTransport()
await server.connect(transport)
await new Promise(resolve => setTimeout(resolve, 200))
await server.server.notification({
  method: 'notifications/claude/channel',
  params: {
    content: '[频道] probe',
    meta: {
      event: 'teams_channel_update',
      teams_team_id: '601802108015074132',
      teams_channel_id: '608005672879327493',
      teams_channel_name: 'probe-channel',
      message_id: 'probe-1',
      chat_id: 'teams_probe',
    },
  },
})
await new Promise(resolve => setTimeout(resolve, 200))
process.exit(0)
