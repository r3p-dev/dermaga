import { getContext, setContext } from 'svelte'
import type { ProjectDetailResponse } from '#lib/types/api.js'

export interface ProjectWorkspace {
	readonly detail: ProjectDetailResponse
	refresh: () => Promise<void>
}

const KEY = 'projectWorkspace'

export const setProjectWorkspace = (value: ProjectWorkspace) =>
	setContext(KEY, value)
export const projectWorkspace = () => getContext<ProjectWorkspace>(KEY)
