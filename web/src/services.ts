/** Ready-made applications. Each is a public Docker image with the folders it must keep. */
export const services = [
  { id: 'uptime-kuma', name: 'Uptime Kuma', about: 'Watch your sites and get alerted', image: 'louislam/uptime-kuma:1', port: 3001, volumes: ['/app/data'] },
  { id: 'n8n', name: 'n8n', about: 'Automate workflows between services', image: 'n8nio/n8n:latest', port: 5678, volumes: ['/home/node/.n8n'], env: { N8N_SECURE_COOKIE: 'false' }, memoryMb: 1024 },
  { id: 'gitea', name: 'Gitea', about: 'Host your own Git repositories', image: 'gitea/gitea:1', port: 3000, volumes: ['/data'] },
  { id: 'vaultwarden', name: 'Vaultwarden', about: 'Password manager compatible with Bitwarden', image: 'vaultwarden/server:latest', port: 80, volumes: ['/data'] },
  { id: 'adminer', name: 'Adminer', about: 'Browse your databases in the browser', image: 'adminer:latest', port: 8080, volumes: [] },
  { id: 'it-tools', name: 'IT Tools', about: 'Handy converters and generators', image: 'corentinth/it-tools:latest', port: 80, volumes: [] },
]

export type Service = (typeof services)[number]
