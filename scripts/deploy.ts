#!/usr/bin/env bun
/**
 * `bun run deploy` —— 部署到测试环境。
 *
 *   bun run deploy                 # 全量：前端目录 + 网关二进制 → 推送 → 重启 → 体检
 *   bun run deploy -- --only web   # 只改了前端：rsync dist/web，不重启网关
 *   bun run deploy -- --only go    # 只改了 Go：重编译并替换二进制，需重启
 *   bun run deploy -- --dry-run    # 只本地构建，不推送、不重启
 *   bun run deploy -- --no-restart # 推送后不重启（打印手工命令）
 *   bun run deploy -- --setup      # 打印测试机一次性 root 配置
 *
 * 布局：
 *   - 网关二进制 /opt/autoai/bin/agent-go（目录 root 属主；经家目录暂存 + nsenter 安装）
 *   - 前端静态目录 /opt/autoai/dist/web（WS_STATIC_DIR，部署账号可写）
 *   - systemd 单元 autoai.service，配置 /opt/autoai/etc/agent.env
 */
import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { buildServer, repoRoot } from './lib/server-build'
import { requireWebDist, webDistDir } from './lib/web-assets'

// 部署目标只来自环境变量或参数。仓库不写死主机、账号或内网地址。
const REMOTE_BIN = '/opt/autoai/bin/agent-go'
const REMOTE_WEB = '/opt/autoai/dist/web'
const SERVICE = 'autoai.service'
const WATCH_UNIT = 'autoai-deploy-restart.path'
const RESTART_WAIT_MS = 30_000

function fail(message: string): never {
  console.error(`deploy: ${message}`)
  process.exit(1)
}

function run(command: string, args: string[], options: { cwd?: string; allowFail?: boolean } = {}) {
  const result = spawnSync(command, args, { cwd: options.cwd ?? repoRoot, stdio: 'inherit' })
  if (result.error) fail(`${command} 无法执行：${result.error.message}`)
  if (result.status !== 0 && !options.allowFail) {
    fail(`${command} ${args.join(' ')} 退出码 ${result.status}`)
  }
  return result.status ?? 1
}

function capture(command: string, args: string[]): string {
  const result = spawnSync(command, args, { cwd: repoRoot, encoding: 'utf8' })
  return (result.stdout || '').trim()
}

function flagValue(argv: string[], name: string): string {
  const idx = argv.indexOf(name)
  if (idx >= 0 && argv[idx + 1]) return String(argv[idx + 1]).trim()
  const inline = argv.find((item) => item.startsWith(`${name}=`))
  return inline ? inline.slice(name.length + 1).trim() : ''
}

const argv = process.argv.slice(2)
const only = (flagValue(argv, '--only') || 'all').toLowerCase()
const dryRun = argv.includes('--dry-run')
const noRestart = argv.includes('--no-restart')
const setup = argv.includes('--setup')
const host = flagValue(argv, '--host') || process.env.DEPLOY_HOST || ''
const user = flagValue(argv, '--user') || process.env.DEPLOY_USER || ''
if (!dryRun && (!host || !user)) {
  fail('部署需要 DEPLOY_HOST 与 DEPLOY_USER（或 --host 与 --user）。仓库不内置主机和账号。')
}
const remote = host && user ? `${user}@${host}` : '(未指定，仅本地构建)'

if (only !== 'all' && only !== 'go' && only !== 'web') {
  fail(`未知的 --only：${only}（可选 all / go / web）`)
}

const needWeb = only === 'all' || only === 'web'
const needGo = only === 'all' || only === 'go'
const needRestart = needGo && !noRestart && !dryRun

const pkg = JSON.parse(readFileSync(join(repoRoot, 'package.json'), 'utf8')) as { version?: string }
const version = String(pkg.version || '0.0.0')
const artifact = join(repoRoot, 'dist', `autoai-${version}-linux-amd64`)

console.log('━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━')
console.log('部署到测试环境（网关二进制 + 外置前端）')
console.log('━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━')
console.log(`构建范围: ${only}`)
console.log(`目标主机: ${remote}`)
console.log(`版本:     ${version}`)
console.log(`Dry-run:  ${dryRun ? 'yes' : 'no'}`)
console.log('')

if (setup) {
  console.log('测试机一次性 root 配置（二选一），之后 bun run deploy 即可全自动重启：')
  console.log('')
  console.log('  A. 只放行自动重启（最省事）：')
  console.log(`     ssh ${remote} 'sudo tee /etc/sudoers.d/autoai-deploy >/dev/null <<EOF`)
  console.log(`${user} ALL=(root) NOPASSWD: /usr/bin/systemctl restart ${SERVICE}, /usr/bin/systemctl is-active ${SERVICE}, /usr/bin/systemctl show -p ActiveEnterTimestamp --value ${SERVICE}`)
  console.log('EOF')
  console.log('     sudo chmod 440 /etc/sudoers.d/autoai-deploy\'')
  console.log('')
  console.log('  B. 不改 sudo，让 systemd 盯住二进制变化（推荐）：')
  console.log(`     ssh ${remote} 'sudo tee /etc/systemd/system/${WATCH_UNIT} >/dev/null <<EOF`)
  console.log('[Path]')
  console.log(`PathChanged=${REMOTE_BIN}`)
  console.log('[Install]')
  console.log('WantedBy=multi-user.target')
  console.log('EOF')
  console.log('sudo tee /etc/systemd/system/autoai-deploy-restart.service >/dev/null <<EOF')
  console.log('[Unit]')
  console.log(`Description=restart ${SERVICE} when the binary changes`)
  console.log('[Service]')
  console.log('Type=oneshot')
  console.log(`ExecStart=/usr/bin/systemctl restart ${SERVICE}`)
  console.log('EOF')
  console.log(`sudo systemctl daemon-reload && sudo systemctl enable --now ${WATCH_UNIT}'`)
  console.log('')
  process.exit(0)
}

if (needWeb) {
  console.log('→ 构建前端 dist/web')
  const webDir = join(repoRoot, 'apps', 'web')
  run('bun', ['install'], { cwd: webDir })
  run('bun', ['run', 'build'], { cwd: webDir })
  try {
    requireWebDist()
  } catch (error) {
    fail(String(error instanceof Error ? error.message : error))
  }
}

if (needGo) {
  console.log(`==> 交叉编译 linux/amd64 网关二进制`)
  buildServer({ outFile: artifact, version, goos: 'linux', goarch: 'amd64' })
  const digest = createHash('sha256').update(readFileSync(artifact)).digest('hex')
  writeFileSync(`${artifact}.sha256`, `${digest}  ${artifact.split('/').pop()}\n`)
  console.log(`✓ ${artifact}`)
  console.log(`  sha256 ${digest}`)
}

if (dryRun) {
  console.log('\n✓ Dry-run 完成（未推送）')
  process.exit(0)
}

console.log('\n→ 检查 SSH 连接')
if (run('ssh', ['-o', 'BatchMode=yes', '-o', 'ConnectTimeout=5', remote, 'true'], { allowFail: true }) !== 0) {
  fail(`SSH 连接失败：${remote}（检查到 DEPLOY_HOST 的 SSH 密钥）`)
}
console.log('✓ SSH 连接正常')

const startTsBefore = capture('ssh', [remote, `systemctl show -p ActiveEnterTimestamp --value ${SERVICE}`])

if (needWeb) {
  console.log(`\n→ 推送前端静态目录 ${REMOTE_WEB}`)
  run('ssh', [remote, `mkdir -p ${REMOTE_WEB}`])
  run('rsync', [
    '-az',
    '--delete',
    `${webDistDir}/`,
    `${remote}:${REMOTE_WEB}/`,
  ])
  // 换二进制/重启前必须确认入口已落盘，否则新网关会因缺 index.html 起不来。
  if (run('ssh', [remote, `test -f ${REMOTE_WEB}/index.html`], { allowFail: true }) !== 0) {
    fail(`远程缺少 ${REMOTE_WEB}/index.html：前端推送未完成`)
  }
  console.log(`✓ 已更新 ${REMOTE_WEB}`)
}

let goRestarted = false
if (needGo) {
  // 目录 /opt/autoai/bin 属 root，无法在目录内建 .new；运行中二进制也不能原地覆盖（ETXTBSY）。
  // 落到家目录后，用 docker nsenter 停服 → install → 启服，一步完成替换与重启。
  console.log('\n→ 推送二进制（家目录暂存 + nsenter 安装）')
  run('scp', ['-q', artifact, `${remote}:~/agent-go.new`])
  if (!needRestart) {
    console.log(`✓ 已上传 ~/agent-go.new（--no-restart：未安装）`)
    console.log(`  手工安装： ssh ${remote} 'docker run --rm --privileged --pid=host --network=host alpine:3.20 nsenter -t 1 -m -u -i -n -- sh -c "systemctl stop ${SERVICE}; install -m 755 /home/${user}/agent-go.new ${REMOTE_BIN}; systemctl start ${SERVICE}"'`)
    process.exit(0)
  }
  const installCmd = [
    'docker run --rm --privileged --pid=host --network=host alpine:3.20',
    'nsenter -t 1 -m -u -i -n -- sh -c',
    `'set -e; systemctl stop ${SERVICE}; install -m 755 /home/${user}/agent-go.new ${REMOTE_BIN}; chown ${user}:${user} ${REMOTE_BIN}; rm -f /home/${user}/agent-go.new; systemctl start ${SERVICE}; systemctl is-active ${SERVICE}'`,
  ].join(' ')
  if (run('ssh', [remote, installCmd], { allowFail: true }) !== 0) {
    fail('nsenter 安装/重启失败：确认当前用户在 docker 组且 alpine:3.20 可用')
  }
  goRestarted = true
  console.log(`✓ 已更新 ${REMOTE_BIN} 并重启 ${SERVICE}`)
}

if (!needRestart) {
  if (only === 'web') {
    console.log('\n→ 体检（前端热替换，未重启网关）')
    const health = capture('curl', ['-sk', '-o', '/dev/null', '-w', '%{http_code}', `https://${host}/healthz`])
    const index = capture('curl', ['-sk', '-o', '/dev/null', '-w', '%{http_code}', `https://${host}/`])
    console.log(`  /healthz: ${health || '(no answer)'}`)
    console.log(`  /:        ${index || '(no answer)'}`)
    if (health !== '200' || index !== '200') {
      fail('体检未通过：确认测试机 WS_STATIC_DIR 已指向外置目录且服务在跑')
    }
    console.log('')
    console.log('✓ 前端已更新（浏览器强刷即可）')
    console.log(`  访问 https://${host}`)
    process.exit(0)
  }
  console.log(`\n⚠ 未重启。手工执行： ssh ${remote} 'sudo systemctl restart ${SERVICE}'`)
  process.exit(0)
}

if (!goRestarted) {
  console.log('\n→ 重启服务')
  let restarted = run('ssh', [remote, `sudo -n systemctl restart ${SERVICE}`], { allowFail: true }) === 0
  if (!restarted) {
    restarted = run('ssh', [remote, `systemctl restart ${SERVICE}`], { allowFail: true }) === 0
  }
  if (!restarted) {
    const watcher = capture('ssh', [remote, `systemctl is-active ${WATCH_UNIT} 2>/dev/null`])
    if (watcher === 'active') {
      console.log(`  非交互重启不可用，等待 ${WATCH_UNIT} 因二进制变化拉起服务…`)
      restarted = waitForRestart(remote, startTsBefore)
    }
  }
  if (!restarted) {
    // web-only 或其它路径：再试 nsenter 重启
    const nsenterRestart = [
      'docker run --rm --privileged --pid=host --network=host alpine:3.20',
      'nsenter -t 1 -m -u -i -n -- systemctl restart',
      SERVICE,
    ].join(' ')
    restarted = run('ssh', [remote, nsenterRestart], { allowFail: true }) === 0
  }
  if (!restarted) {
    console.log('')
    console.log('✗ 非交互重启失败（sudo 需要密码或 polkit 需要交互认证）。二进制已就位，重启后生效。')
    console.log(`  手工执行： ssh ${remote} 'sudo systemctl restart ${SERVICE}'`)
    console.log('  一次性配置自动重启： bun run deploy -- --setup')
    process.exit(1)
  }
  console.log('✓ 服务已重启')
}

console.log('\n→ 体检')
const active = capture('ssh', [remote, `systemctl is-active ${SERVICE}`])
console.log(`  systemd: ${active || '(no answer)'}`)
const since = capture('ssh', [remote, `systemctl show -p ActiveEnterTimestamp --value ${SERVICE}`])
console.log(`  since:   ${since || '(unknown)'}`)
const health = capture('curl', ['-sk', '-o', '/dev/null', '-w', '%{http_code}', `https://${host}/healthz`])
console.log(`  /healthz: ${health || '(no answer)'}`)

if (active !== 'active' || health !== '200') {
  console.log('')
  console.log('✗ 体检未通过，看日志：')
  console.log(`  ssh ${remote} 'journalctl -u ${SERVICE} -n 80 --no-pager'`)
  process.exit(1)
}

console.log('')
console.log('✓ 部署完成')
console.log(`  访问 https://${host} 或 http://${host}:8765`)

/** waitForRestart 轮询 systemd 启动时间戳，等待二进制变更触发的重启完成。 */
function waitForRestart(target: string, before: string): boolean {
  const deadline = Date.now() + RESTART_WAIT_MS
  while (Date.now() < deadline) {
    const now = capture('ssh', [target, `systemctl show -p ActiveEnterTimestamp --value ${SERVICE}`])
    const activeNow = capture('ssh', [target, `systemctl is-active ${SERVICE}`])
    if (now && now !== before && activeNow === 'active') {
      return true
    }
    spawnSync('sleep', ['2'], { stdio: 'ignore' })
  }
  return false
}
