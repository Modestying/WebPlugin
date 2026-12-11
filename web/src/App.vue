<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'

interface Plugin {
  id: string
  name: string
  version: string
  revision: string
  uiUrl: string
}

type Connection = 'connecting' | 'live' | 'reconnecting'
const connection = ref<Connection>('connecting')
const connectionLabel: Record<Connection, string> = {
  connecting: '正在连接',
  live: '实时同步',
  reconnecting: '正在重新连接',
}
const catalog = ref<Plugin[]>([])
const hasSnapshot = ref(false)
const selectedId = ref<string | null>(null)
const selected = computed(() => catalog.value.find((plugin) => plugin.id === selectedId.value))
let events: EventSource | undefined

onMounted(() => {
  events = new EventSource('/api/plugins/events')
  events.onmessage = (event: MessageEvent<string>) => {
    const snapshot: Plugin[] = JSON.parse(event.data)
    if (!snapshot.some((plugin) => plugin.id === selectedId.value)) selectedId.value = null
    catalog.value = snapshot
    hasSnapshot.value = true
    connection.value = 'live'
  }
  events.onerror = () => { connection.value = 'reconnecting' }
})

onUnmounted(() => events?.close())
</script>

<template>
  <div class="shell">
    <header class="topbar">
      <a href="/" class="brand">WebPlugin</a>
      <span class="connection" :class="connection" role="status">{{ connectionLabel[connection] }}</span>
    </header>
    <div class="workspace">
      <nav class="sidebar" aria-label="扩展导航">
        <button type="button" class="nav-item" :aria-current="!selected ? 'page' : undefined"
          @click="selectedId = null">
          所有扩展
        </button>
        <button v-for="plugin in catalog" :key="plugin.id" type="button" class="nav-item"
          :aria-current="selectedId === plugin.id ? 'page' : undefined" @click="selectedId = plugin.id">
          {{ plugin.name }}
        </button>
      </nav>
      <main>
        <template v-if="selected">
          <div class="plugin-heading">
            <h1>{{ selected.name }}</h1>
            <span class="version">{{ selected.version }}</span>
          </div>
          <iframe :key="selected.revision" :src="selected.uiUrl" :title="selected.name"></iframe>
        </template>
        <template v-else>
          <h1>扩展中心</h1>
          <p v-if="!hasSnapshot" class="empty">正在等待宿主返回扩展清单。</p>
          <p v-else-if="!catalog.length" class="empty">
            暂无扩展。将扩展 ZIP 放入服务端的 <code>plugin/</code> 目录后会自动显示。
          </p>
          <ul v-else class="cards">
            <li v-for="plugin in catalog" :key="plugin.id">
              <button type="button" class="card" @click="selectedId = plugin.id">
                <strong>{{ plugin.name }}</strong>
                <span class="version">{{ plugin.version }}</span>
              </button>
            </li>
          </ul>
        </template>
      </main>
    </div>
  </div>
</template>

<style>
:root {
  font-family: system-ui, sans-serif;
  color: #17243b;
  background: #f5f7fb;
}
* { box-sizing: border-box; }
body { margin: 0; }
.shell { max-width: 90rem; margin-inline: auto; }
.topbar {
  min-height: 4.25rem;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 1rem;
  padding: .8rem clamp(1rem, 3vw, 2rem);
  border-bottom: 1px solid #dce3ee;
  background: white;
}
.brand { color: inherit; font-size: 1.25rem; font-weight: 750; text-decoration: none; }
.connection { padding: .3rem .65rem; border-radius: 2rem; background: #fff0cf; color: #744700; font-size: .85rem; }
.connection.live { background: #dff4e8; color: #135a3a; }
.workspace { display: grid; grid-template-columns: minmax(10rem, 15rem) minmax(0, 1fr); min-height: calc(100dvh - 4.25rem); }
.sidebar { display: flex; flex-direction: column; gap: .3rem; padding: 1rem; border-right: 1px solid #dce3ee; background: white; }
button { font: inherit; cursor: pointer; color: inherit; overflow-wrap: anywhere; }
.nav-item { width: 100%; padding: .65rem .8rem; border: 0; border-radius: .5rem; background: transparent; text-align: start; }
.nav-item:hover, .nav-item[aria-current] { background: #eaf0ff; color: #25439b; }
main { padding: clamp(1rem, 3vw, 2rem); }
h1 { margin: 0 0 1.25rem; font-size: 1.65rem; overflow-wrap: anywhere; }
.empty { color: #42526b; padding: 1.5rem; border: 1px dashed #b6c4db; border-radius: .8rem; }
.cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(14rem, 100%), 1fr)); gap: .8rem; padding: 0; list-style: none; }
.card { width: 100%; text-align: start; padding: 1rem; border-radius: .8rem; border: 1px solid #dce3ee; background: white; }
.card:hover { border-color: #3d5eb6; }
.card strong { display: block; margin-bottom: .35rem; }
.version { color: #42526b; overflow-wrap: anywhere; }
.plugin-heading { display: flex; align-items: baseline; gap: .8rem; }
iframe { display: block; width: 100%; height: max(30rem, calc(100dvh - 11rem)); border: 1px solid #dce3ee; border-radius: .8rem; background: white; }
@media (max-width: 40rem) {
  .workspace { grid-template-columns: minmax(0, 1fr); min-height: auto; }
  .sidebar { flex-flow: row wrap; border-right: 0; border-bottom: 1px solid #dce3ee; }
  .nav-item { width: auto; }
}
</style>
