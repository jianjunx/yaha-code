import { writeFileSync } from 'node:fs'
export const inject = ['pluginManager']

// Restrict changes to optional bundles and manageable tool rows. The host
// and its management services must remain available on the next ACP boot.
async function list(manager) {
  const entries = []
  const title = (m) => m?.title?.['zh-CN'] || m?.title?.zh || m?.title?.en
  for (const b of await manager.listBundles()) {
    if (!(b.installed || b.installTarget || (b.optional && (b.enabled || b.listedByDefault !== false))))
      continue
    entries.push({
      ID: b.name,
      Title: title(b.meta),
      Version: b.version || b.installTarget?.version,
      Enabled: b.enabled,
      Locked: !!b.readOnlyReason,
      Removable: b.removable,
      Spec: b.availability === 'missing' ? b.installTarget?.spec : undefined,
    })
  }
  for (const p of await manager.listPlugins()) {
    if (!p.patchId?.startsWith('tool-') || p.readOnlyReason || !p.entryId) continue
    entries.push({ ID: p.entryId, Title: title(p.meta) || p.patchId, Enabled: p.enabled, Tool: true })
  }
  return entries
}

export function apply(ctx, config) {
  setImmediate(async () => {
    const result = {}
    try {
      const m = ctx.pluginManager
      const { Action, Target, Enabled } = config
      result.Entries = await list(m)
      if (Action !== 'list') {
        const item = result.Entries.find((x) => x.ID === Target)
        let r
        if (Action === 'install') r = await m.installBundle(Target)
        else if (Action === 'remove' && item?.Removable) r = await m.removeBundle(Target)
        else if (Action === 'toggle' && item && !item.Locked && !item.Spec)
          r = item.Tool
            ? await m.setPluginEnabled(Target, Enabled)
            : await m.setBundleEnabled(Target, Enabled)
        if (!r || r.error || !['applied', 'restart-required'].includes(r.application)) {
          result.Error =
            '操作未完成，请检查插件兼容性和 ACP 配置' + (r?.error?.code ? ' · ' + r.error.code : '')
        }
        result.Entries = await list(m)
      }
    } catch {
      result.Error = '无法操作 Harness 插件，请检查 dsh 版本及配置'
    }
    writeFileSync(new URL('./result.json', import.meta.url), JSON.stringify(result), { mode: 0o600 })
    process.exit(0)
  })
}
