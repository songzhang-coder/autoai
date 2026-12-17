/** 手写 HTML 插件页用的脚本入口：<script src="plugin-sdk.js"> 后经 window.AutoaiPluginSDK 使用。 */
import * as sdk from './index'

;(globalThis as typeof globalThis & { AutoaiPluginSDK: typeof sdk }).AutoaiPluginSDK = sdk
