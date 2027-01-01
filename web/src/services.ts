export type Service = {
  id: string
  name: string
  about: string
  image: string
  port: number
  volumes: string[]
  env?: Record<string, string>
  memoryMb?: number
}

/** Ready-made applications. Each is a public Docker image with the folders it must keep. */
export const services: Service[] = [
  { id: 'uptime-kuma', name: 'Uptime Kuma', about: 'Watch your sites and get alerted', image: 'louislam/uptime-kuma:1', port: 3001, volumes: ['/app/data'] },
  { id: 'n8n', name: 'n8n', about: 'Automate workflows between services', image: 'n8nio/n8n:latest', port: 5678, volumes: ['/home/node/.n8n'], env: { N8N_SECURE_COOKIE: 'false' }, memoryMb: 1024 },
  { id: 'gitea', name: 'Gitea', about: 'Host your own Git repositories', image: 'gitea/gitea:1', port: 3000, volumes: ['/data'] },
  { id: 'vaultwarden', name: 'Vaultwarden', about: 'Password manager compatible with Bitwarden', image: 'vaultwarden/server:latest', port: 80, volumes: ['/data'] },
  { id: 'adminer', name: 'Adminer', about: 'Browse your databases in the browser', image: 'adminer:latest', port: 8080, volumes: [] },
  { id: 'it-tools', name: 'IT Tools', about: 'Handy converters and generators', image: 'corentinth/it-tools:latest', port: 80, volumes: [] },
  { id: 'grafana', name: 'Grafana', about: 'Dashboards. Sign in as admin / admin and change it', image: 'grafana/grafana:latest', port: 3000, volumes: ['/var/lib/grafana'] },
  { id: 'memos', name: 'Memos', about: 'Quick private notes', image: 'neosmemo/memos:stable', port: 5230, volumes: ['/var/opt/memos'] },
  { id: 'trilium', name: 'Trilium', about: 'A personal knowledge base', image: 'triliumnext/trilium:latest', port: 8080, volumes: ['/home/node/trilium-data'], memoryMb: 1024 },
  { id: 'linkding', name: 'linkding', about: 'Save and find bookmarks. Set a password below to sign in', image: 'sissbruecker/linkding:latest', port: 9090, volumes: ['/etc/linkding/data'], env: { LD_SUPERUSER_NAME: 'admin', LD_SUPERUSER_PASSWORD: '' } },
  { id: 'freshrss', name: 'FreshRSS', about: 'Follow news feeds', image: 'freshrss/freshrss:latest', port: 80, volumes: ['/var/www/FreshRSS/data'] },
  { id: 'actual', name: 'Actual Budget', about: 'Plan your money privately', image: 'actualbudget/actual-server:latest', port: 5006, volumes: ['/data'] },
  { id: 'mealie', name: 'Mealie', about: 'Recipes and meal plans. Change the default login', image: 'ghcr.io/mealie-recipes/mealie:latest', port: 9000, volumes: ['/app/data'], memoryMb: 1024 },
  { id: 'filebrowser', name: 'File Browser', about: 'Manage files. The first password is in the logs', image: 'filebrowser/filebrowser:latest', port: 80, volumes: ['/srv', '/database', '/config'] },
  { id: 'node-red', name: 'Node-RED', about: 'Wire devices and APIs together', image: 'nodered/node-red:latest', port: 1880, volumes: ['/data'] },
  { id: 'changedetection', name: 'changedetection', about: 'Get told when a web page changes', image: 'ghcr.io/dgtlmoon/changedetection.io:latest', port: 5000, volumes: ['/datastore'] },
  { id: 'heimdall', name: 'Heimdall', about: 'A start page for your apps', image: 'lscr.io/linuxserver/heimdall:latest', port: 80, volumes: ['/config'] },
  { id: 'excalidraw', name: 'Excalidraw', about: 'Sketch diagrams', image: 'excalidraw/excalidraw:latest', port: 80, volumes: [] },
  { id: 'drawio', name: 'draw.io', about: 'Full diagram editor', image: 'jgraph/drawio:latest', port: 8080, volumes: [], memoryMb: 1024 },
  { id: 'cyberchef', name: 'CyberChef', about: 'Decode, convert and analyse data', image: 'ghcr.io/gchq/cyberchef:latest', port: 8080, volumes: [] },
]
