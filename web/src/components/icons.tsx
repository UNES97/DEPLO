import { GitBranch } from 'lucide-react'
import { siBitbucket, siDocker, siGithub, siGitlab } from 'simple-icons'

const hosts = { 'github.com': siGithub, 'gitlab.com': siGitlab, 'bitbucket.org': siBitbucket }

function parse(url: string) {
  try {
    return new URL(url)
  } catch {
    return undefined
  }
}

export function BrandIcon({ path, size = 16 }: { path: string; size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
      <path d={path} />
    </svg>
  )
}

export const GitHubIcon = ({ size }: { size?: number }) => <BrandIcon path={siGithub.path} size={size} />

/** The mark of the service hosting a repository, Docker for an image, or a generic branch. */
export function RepoIcon({ url, image, size = 16 }: { url: string; image?: string; size?: number }) {
  if (image) return <BrandIcon path={siDocker.path} size={size} />
  const brand = hosts[parse(url)?.host as keyof typeof hosts]
  return brand ? <BrandIcon path={brand.path} size={size} /> : <GitBranch size={size} aria-hidden="true" />
}

export const sourceName = (app: { repoUrl: string; image: string }) => app.image || repoName(app.repoUrl)

export function repoName(url: string) {
  return parse(url)?.pathname.replace(/^\/|\.git$|\/$/g, '') || url
}

export function Logo({ size = 24 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 32 32" aria-hidden="true">
      <rect width="32" height="32" rx="8" fill="#45c9bb" />
      <path d="M8 22.500L16 7l8 15.500-8-4.500z" fill="#0c1716" />
    </svg>
  )
}
