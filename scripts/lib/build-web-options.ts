/**
 * `build:web` 的运行参数解析（与脚本本体分离，便于单测）。
 */

/** 是否跳过 apps/web 内层 `bun install`：`--skip-install` 或 `AUTOBOT_BUILD_WEB_SKIP_INSTALL=1`。 */
export function shouldSkipInstall(
  argv: readonly string[] = process.argv,
  env: Record<string, string | undefined> = process.env,
): boolean {
  return argv.includes('--skip-install') || env.AUTOBOT_BUILD_WEB_SKIP_INSTALL === '1'
}
