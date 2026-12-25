// ACP exposes model controls only. Apply the native preset after Harness has
// restored the session's pinned permissions, before ACP accepts a prompt.
import { writeFileSync } from 'node:fs'

export const name = 'yaha-permission'
export const inject = ['permissionPresets']
export function apply(ctx, config) {
  ctx.on('agent/created', async ({ agent, signal }) => {
    const session = agent.session
    if (session.header.parentSession || session.header.origin === 'subagent') return
    let actual = '',
      team = ''
    if (config.mode) {
      const service = ctx.permissionPresets
      const preset = config.mode === 'native' ? service.defaultPreset : config.mode
      const spec = service.resolve(preset)
      if (config.mode !== 'native') {
        const approval = preset === 'danger-full-access' ? 'never' : 'ask'
        if (spec.sandbox !== preset || spec.approval !== approval)
          throw new Error('Harness 权限预设与所选沙箱或审批策略不一致')
      }
      service.set(session, preset)
      actual = service.current(session)
      if (actual !== preset) throw new Error('Harness 未应用所选权限')
    }
    if (config.team) {
      const teams = ctx.get('agentTeams')
      if (!teams) throw new Error('请先启用 Harness 的 Agent Teams 插件')
      await teams.setEnabled(agent, config.team === 'on', signal)
      team = teams.isEnabled(agent) ? 'on' : 'off'
    }
    writeFileSync(
      new URL('./applied', import.meta.url),
      JSON.stringify({ sessionId: session.id, preset: actual, team }),
      { mode: 0o600 },
    )
  })
}
