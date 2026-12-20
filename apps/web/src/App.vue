<script setup lang="ts">
import SurfaceTransition from "./components/SurfaceTransition.vue"
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import NotificationCenter from './components/NotificationCenter.vue'
import AppToast from './components/AppToast.vue'
import RequestProgress from './components/RequestProgress.vue'
import type ReceiptEntryComponent from './components/ReceiptEntry.vue'
import TabBar from './components/TabBar.vue'
import { useEntrySheet } from './composables/useEntrySheet'
import { useSession } from './composables/useSession'
import { APP_ROUTES } from './router'

const route = useRoute()
const EntrySheet = defineAsyncComponent(() => import('./components/EntrySheet.vue'))
const ReceiptEntry = defineAsyncComponent(() => import('./components/ReceiptEntry.vue'))
const router = useRouter()
const session = useSession()
const entry = useEntrySheet()
const receiptEntry = ref<InstanceType<typeof ReceiptEntryComponent>>()
const receiptRequested = ref(false)
const { authed, booted, hasHousehold } = session

const notificationScope = computed(() => JSON.stringify([session.me.value?.household_id, session.me.value?.user_id]))
function openReceiptEntry() {
  if (receiptEntry.value) receiptEntry.value.open()
  else receiptRequested.value = true
}
watch(receiptEntry, picker => {
  if (receiptRequested.value) picker?.open()
})
watch(notificationScope, () => { receiptRequested.value = false })
const onPublicRoute = computed(() => APP_ROUTES.has(String(route.name)))
const shouldOpenBills = computed(() => authed.value && hasHousehold.value && (onPublicRoute.value || route.name === 'onboarding'))

/** Public landing pages never render private data; protected pages need a session. */
function syncRoute() {
  if (!booted.value || !route.name) return
  if (!authed.value && !onPublicRoute.value) router.replace('/')
  else if (authed.value && !hasHousehold.value && route.name !== 'onboarding') {
    router.replace({ name: 'onboarding', query: route.query.invite ? { invite: route.query.invite } : {} })
  } else if (shouldOpenBills.value) {
    router.replace('/bills')
  }
}

watch([authed, booted, hasHousehold, () => route.name], syncRoute, { immediate: true })
watch(authed, signedIn => {
  if (!signedIn) entry.closeEntry()
})

let expiredTimer = 0
onMounted(() => {
  void session.boot().then(syncRoute)
  // A session can expire without a navigation; keep the URL honest.
  expiredTimer = window.setInterval(() => {
    if (authed.value && document.visibilityState === 'visible') void session.refreshMe().catch(() => undefined)
  }, 5 * 60 * 1000)
})
onBeforeUnmount(() => {
  window.clearInterval(expiredTimer)
  document.body.classList.remove('no-scroll')
})
</script>

<template>
  <div v-if="(!booted && !onPublicRoute) || !route.name || shouldOpenBills" class="boot-splash" role="status" aria-live="polite">
    <img src="/icons/icon-192.png" alt="" />
    <p>正在打开小家…</p>
  </div>

  <router-view v-else-if="(!authed && onPublicRoute) || (authed && !hasHousehold && route.name === 'onboarding')"
    v-slot="{ Component }">
    <component :is="Component" :class="{ 'app-enter': authed }" />
  </router-view>

  <div v-else-if="hasHousehold" :key="notificationScope" class="app-shell app-enter">
    <div v-if="authed" class="app-notifications">
      <NotificationCenter :key="notificationScope" :scope="notificationScope" />
    </div>
    <TabBar @entry="entry.openEntry()" @receipt="openReceiptEntry" />
    <main class="app-main">
      <router-view v-slot="{ Component, route: current }">
        <SurfaceTransition name="view" mode="out-in">
          <KeepAlive :include="['BillsView', 'ChartsView', 'SpendingStructureView', 'AssetsView', 'MeView']">
            <component :is="Component" :key="current.path.startsWith('/work/') ? current.path + notificationScope : current.path" />
          </KeepAlive>
        </SurfaceTransition>
      </router-view>
    </main>
  </div>

  <Teleport v-if="hasHousehold" to="body">
    <ReceiptEntry v-if="receiptRequested && session.canWrite.value" :key="notificationScope" ref="receiptEntry"
      @saved="entry.notifySaved" />
    <SurfaceTransition>
      <EntrySheet v-if="entry.open.value" :transaction="entry.editing.value" :copy-source="entry.copying.value" :preset-type="entry.presetType.value"
        @close="entry.closeEntry()" @saved="entry.closeEntry()" />
    </SurfaceTransition>
  </Teleport>
  <AppToast />
  <RequestProgress />
</template>

<style scoped>
.boot-splash {
  min-height: 100dvh;
  display: grid;
  place-content: center;
  justify-items: center;
  gap: 10px;
  color: var(--muted);
  font-size: 13px;
}
.boot-splash img {
  width: 84px;
  height: 84px;
  object-fit: contain;
  border-radius: 24px;
}
.app-enter { animation: backdrop-in var(--motion-base) var(--ease-soft); }
.app-shell {
  --notification-top-padding: calc(env(safe-area-inset-top) + 6px);
  --notification-bar-height: calc(var(--touch-min) + var(--notification-top-padding));
  min-height: 100dvh;
  background: var(--bg);
}
.app-notifications {
  position: sticky;
  top: 0;
  z-index: 25;
  background: var(--bg);
  display: flex;
  justify-content: flex-end;
  padding: var(--notification-top-padding) max(12px, env(safe-area-inset-right)) 0;
  pointer-events: none;
}
.app-notifications > :deep(*) { pointer-events: auto; }
@media (max-width: 1023px) {
  :global(html) {
    scroll-padding-bottom: calc(var(--tab-h) + env(safe-area-inset-bottom) + 16px);
  }
}
.app-main {
  padding-bottom: calc(var(--tab-h) + env(safe-area-inset-bottom) + 16px);
  min-height: 100dvh;
}
@media (min-width: 1024px) {
  .app-main {
    margin-inline-start: var(--rail-w);
    padding-bottom: 24px;
    display: flex;
    justify-content: center;
  }
  .app-main > :deep(*) {
    width: 100%;
    max-width: 980px;
  }
}
</style>
