// Entry of the bundle the MCP module embeds and serves itself (/assets/mcp/): it registers
// <iota-mcp-app> and <iota-mcp-ref>, so a page only needs the element and this script.
import { defineMCPElements, mountMCPApp } from '../src/elements'
import './bundle.generated.css'

defineMCPElements()
;(globalThis as { IotaMCP?: { mount: typeof mountMCPApp } }).IotaMCP = { mount: mountMCPApp }
