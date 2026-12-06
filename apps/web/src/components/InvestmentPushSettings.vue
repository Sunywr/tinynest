<script setup lang="ts">
import { onMounted, ref, shallowRef } from 'vue'
import { ApiError, request } from '../services/api'

const apiPath = '/investment-alerts'
const workerPath = '/investment-push/worker.js'
const scope = new URL('./', new URL(workerPath, location.origin)).href
const config = ref<{ available?: boolean; public_key?: string; devices?: string[] }>()
const device = shallowRef<{ id: string; subscription: PushSubscription }>()
const busy = ref(false)
const status = ref('')
const supported = window.isSecureContext && 'serviceWorker' in navigator &&
  'PushManager' in window && 'Notification' in window

async function deviceId(subscription: PushSubscription) {
  const hash = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(subscription.endpoint))
  return Array.from(new Uint8Array(hash), byte => byte.toString(16).padStart(2, '0')).join('')
}

async function registration() {
  const worker = await navigator.serviceWorker.getRegistration(scope)
  return worker?.scope === scope ? worker : undefined
}

async function readyWorker() {
  const worker = await navigator.serviceWorker.register(workerPath, { updateViaCache: 'none' })
  if (worker.active) return worker
  const pending = worker.installing ?? worker.waiting
  if (!pending) throw new Error('浏览器提醒组件尚未就绪，请重试')
  await new Promise<void>((resolve, reject) => {
    function finish(error?: Error) {
      clearTimeout(timeout)
      pending?.removeEventListener('statechange', check)
      if (error) reject(error)
      else resolve()
    }
    function check() {
      if (pending?.state === 'activated') finish()
      if (pending?.state === 'redundant') finish(new Error('浏览器提醒组件加载失败'))
    }
    const timeout = window.setTimeout(() => finish(new Error('浏览器提醒组件加载超时')), 10_000)
    pending.addEventListener('statechange', check)
    check()
  })
  return worker
}

function action<T>(name: 'subscribe' | 'disable' | 'test', body: unknown) {
  return request<T>(`${apiPath}/${name}`, { method: 'POST', body: JSON.stringify(body) })
}

function failure(error: unknown) {
  status.value = error instanceof Error ? error.message : '浏览器提醒暂不可用'
}

async function load() {
  try {
    config.value = await request(apiPath)
    if (!supported || !config.value?.devices?.length) return
    const subscription = await (await registration())?.pushManager.getSubscription()
    if (!subscription) return
    const id = await deviceId(subscription)
    if (config.value.devices.includes(id)) device.value = { id, subscription }
  } catch (error) {
    failure(error)
  }
}

async function toggle() {
  if (busy.value) return
  busy.value = true
  status.value = ''
  try {
    if (device.value) {
      const { id, subscription } = device.value
      await action('disable', { id })
      device.value = undefined
      await subscription.unsubscribe()
      status.value = '已关闭本浏览器的投资研究提醒'
      return
    }
    const encoded = config.value?.public_key
    if (!encoded) return
    const permission = Notification.permission === 'default' ? await Notification.requestPermission() : Notification.permission
    if (permission !== 'granted') throw new Error('请在浏览器的网站权限中允许通知')
    const worker = await readyWorker()
    const previous = await worker.pushManager.getSubscription()
    if (previous) await previous.unsubscribe()
    const applicationServerKey = Uint8Array.from(atob(encoded.replace(/-/g, '+').replace(/_/g, '/')), char => char.charCodeAt(0))
    const subscription = await worker.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey })
    try {
      const { endpoint, keys } = subscription.toJSON()
      const { id } = await action<{ id: string }>('subscribe', { endpoint, keys })
      device.value = { id, subscription }
      status.value = '本浏览器已开启投资研究提醒'
    } catch (error) {
      await subscription.unsubscribe().catch(() => undefined)
      throw error
    }
  } catch (error) {
    failure(error)
  } finally {
    busy.value = false
  }
}

async function sendTest() {
  if (!device.value || busy.value) return
  busy.value = true
  try {
    await action('test', { id: device.value.id })
    status.value = '推送服务已接收测试，请查看系统通知'
  } catch (error) {
    if (error instanceof ApiError && error.status === 410 && device.value) {
      await device.value.subscription.unsubscribe().catch(() => undefined)
      device.value = undefined
    }
    failure(error)
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>

<template>
  <section v-if="config && config.available !== false" class="investment-push" aria-label="浏览器投资研究通知">
    <p v-if="!supported">此浏览器暂不支持系统通知</p>
    <p v-else-if="!device && !config.public_key">投资研究推送服务暂不可用</p>
    <template v-else>
      <button type="button" class="btn-quiet" :disabled="busy || (!device && !config.public_key)" @click="toggle">
        {{ device ? '关闭浏览器投资提醒' : '开启浏览器投资提醒' }}
      </button>
      <button v-if="device" type="button" class="btn-quiet" :disabled="busy" @click="sendTest">发送测试通知</button>
    </template>
    <p v-if="status" role="status">{{ status }}</p>
  </section>
  <p v-else-if="status" role="status">{{ status }} <button type="button" class="btn-quiet" @click="load">重试</button></p>
</template>

<style scoped>
.investment-push { display: flex; flex-wrap: wrap; gap: 6px; }
.investment-push p { flex-basis: 100%; margin: 0; font-size: 13px; color: var(--muted); }
</style>
