<script lang="ts">
	import {
		ApiError,
		getApp,
		getReferenceOptions,
		revealAppEnv,
		updateAppEnv
	} from '#lib/api.js'
	import { classifyEnvEntries, parseEnvFile } from '#lib/envfile.js'
	import type {
		EnvVarInput,
		EnvVarMetadata,
		ReferenceTarget
	} from '#lib/types/api.js'
	import { FileText, Link2, Plus } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Textarea } from '#lib/components/ui/textarea/index.js'
	import EnvVarRow from '../molecules/EnvVarRow.svelte'

	let {
		appId,
		env = [],
		envVersion,
		onUpdated
	}: {
		appId: string
		env: EnvVarMetadata[]
		envVersion?: number
		onUpdated?: (nextEnv: EnvVarMetadata[]) => void
	} = $props()

	const filterAppVars = (list: EnvVarMetadata[] | undefined | null) =>
		(list ?? []).filter((item) => item.source !== 'project')

	let items = $state<EnvVarMetadata[]>([])
	let allEnv = $state<EnvVarMetadata[]>([])
	let currentVersion = $state<number | undefined>(undefined)
	// Plain (non-reactive) variable so $effect does not re-run after save/409 updates it.
	let lastSeenVersion: number | undefined = undefined
	let revealedMap = $state<Record<string, string>>({})
	let newKey = $state('')
	let newVal = $state('')
	let newRuntime = $state(true)
	let newBuildTime = $state(false)
	let bulkMode = $state(false)
	let bulkText = $state('')
	let refOpen = $state(false)
	let refTargets = $state<ReferenceTarget[]>([])
	let refKey = $state('')
	let refTargetIdx = $state(0)
	let refField = $state('')
	let saving = $state(false)
	let error = $state<string | null>(null)
	let savedMsg = $state<string | null>(null)

	$effect(() => {
		allEnv = env
		items = filterAppVars(env)
		if (
			envVersion !== undefined &&
			lastSeenVersion !== undefined &&
			envVersion !== lastSeenVersion
		) {
			revealedMap = {}
		}
		currentVersion = envVersion
		lastSeenVersion = envVersion
	})

	async function openRefPicker() {
		refOpen = !refOpen
		if (refOpen && refTargets.length === 0) {
			try {
				const res = await getReferenceOptions(appId)
				refTargets = (res.targets || []).filter((t) => t.fields.length > 0)
				if (refTargets.length > 0) {
					refTargetIdx = 0
					refField = refTargets[0].fields[0] ?? ''
				}
			} catch (err) {
				error =
					err instanceof Error
						? err.message
						: 'Failed to load reference options'
			}
		}
	}

	async function handleAddReference(e: SubmitEvent) {
		e.preventDefault()
		const k = refKey.trim()
		const t = refTargets[refTargetIdx]
		if (!k || !t || !refField) return
		await saveMerge([
			{
				key: k,
				value: '',
				runtime: true,
				build_time: false,
				reference: {
					target_kind: t.target_kind,
					target_id: t.target_id,
					field: refField
				}
			}
		])
		if (!error) {
			refKey = ''
			refOpen = false
		}
	}

	async function handleReveal(item: EnvVarMetadata) {
		error = null
		try {
			const res = await revealItem(item)
			revealedMap = { ...revealedMap, [item.key]: res.value }
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to reveal'
		}
	}

	const revealItem = (item: EnvVarMetadata) =>
		revealAppEnv(appId, {
			key: item.key,
			scope: item.runtime ? 'runtime' : 'build_time'
		})

	function applyServerResponse(res: {
		env: EnvVarMetadata[]
		env_version?: number
	}) {
		allEnv = res.env || []
		items = filterAppVars(allEnv)
		if (typeof res.env_version === 'number') {
			if (
				lastSeenVersion !== undefined &&
				res.env_version !== lastSeenVersion
			) {
				revealedMap = {}
			}
			currentVersion = res.env_version
			lastSeenVersion = res.env_version
		}
		onUpdated?.(items)
	}

	async function saveMerge(changes: EnvVarInput[]): Promise<number | null> {
		if (saving) return null
		saving = true
		error = null
		savedMsg = null
		try {
			const res = await updateAppEnv(appId, {
				...(currentVersion !== undefined ? { version: currentVersion } : {}),
				mode: 'merge',
				env: changes
			})
			applyServerResponse(res)
			savedMsg = 'Saved. Redeploy to apply changes.'
			setTimeout(() => {
				savedMsg = null
			}, 3000)
			return 200
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to update variables'
			return err instanceof ApiError ? err.status : null
		} finally {
			saving = false
		}
	}

	async function saveDelete(removeKey: string) {
		if (saving) return
		saving = true
		error = null
		savedMsg = null
		try {
			// Replace without reveal calls: keep_value preserves existing typed values server-side,
			// and references are sent back as references.
			const payload: EnvVarInput[] = []
			for (const item of items) {
				if (item.key === removeKey) continue
				if (item.reference) {
					const { target_kind, target_id, field } = item.reference
					payload.push({
						key: item.key,
						value: '',
						runtime: true,
						build_time: false,
						reference: { target_kind, target_id, field }
					})
				} else {
					payload.push({
						key: item.key,
						value: '',
						keep_value: true,
						runtime: item.runtime,
						build_time: item.build_time
					})
				}
			}
			const res = await updateAppEnv(appId, {
				...(currentVersion !== undefined ? { version: currentVersion } : {}),
				mode: 'replace',
				env: payload
			})
			applyServerResponse(res)
			savedMsg = 'Saved. Redeploy to apply changes.'
			setTimeout(() => {
				savedMsg = null
			}, 3000)
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to update variables'
		} finally {
			saving = false
		}
	}

	async function handleAdd(e: SubmitEvent) {
		e.preventDefault()
		const k = newKey.trim()
		if (!k) return
		const status = await saveMerge([
			{
				key: k,
				value: newVal,
				runtime: newRuntime,
				build_time: newBuildTime
			}
		])
		if (status === 200) {
			newKey = ''
			newVal = ''
		}
	}

	async function handleDelete(key: string) {
		await saveDelete(key)
	}

	async function handleBulkApply(e: SubmitEvent) {
		e.preventDefault()
		const parsed = parseEnvFile(bulkText)
		if (parsed.invalid.length > 0) {
			const lines = parsed.invalid
				.map((inv) => `line ${inv.line}: ${inv.reason}`)
				.join('; ')
			error = `Fix invalid lines before saving (${lines}).`
			return
		}
		const classified = classifyEnvEntries(parsed, allEnv)
		const toSave: EnvVarInput[] = [
			...classified.new.map((item) => ({
				key: item.key,
				value: item.value,
				runtime: item.runtime,
				build_time: item.build_time
			})),
			...classified.set_by_project.map((item) => ({
				key: item.key,
				value: item.value,
				runtime: item.runtime,
				build_time: item.build_time
			})),
			// References are skipped by default; non-reference conflicts keep their existing flags.
			...classified.conflict
				.filter((item) => !item.isReference)
				.map((item) => ({
					key: item.key,
					value: item.value,
					runtime: item.runtime,
					build_time: item.build_time
				}))
		]
		if (toSave.length === 0) return
		const status = await saveMerge(toSave)
		if (status === 409) {
			// On HTTP 409, keep bulkText, reload the latest env + version, and re-classify against it.
			saving = true
			try {
				const latest = await getApp(appId)
				allEnv = latest.env || []
				items = filterAppVars(allEnv)
				revealedMap = {}
				currentVersion = latest.env_version
				lastSeenVersion = latest.env_version
			} catch {
				// Keep the 409 error visible.
			} finally {
				saving = false
			}
			return
		}
		if (status === 200) {
			bulkText = ''
			bulkMode = false
		}
	}
</script>

<div class="space-y-4">
	<div class="flex flex-wrap items-center justify-between gap-2">
		<div>
			<h2 class="text-sm font-semibold tracking-tight text-foreground">
				Environment variables
			</h2>
			<p class="mt-0.5 text-[13px] text-muted-foreground">
				Encrypted at rest. Changes take effect on the next deploy or restart. A
				rollback restores that release's snapshot, including variables removed
				later.
			</p>
		</div>
		<div class="flex flex-wrap items-center gap-2">
			<Button
				variant="outline"
				size="sm"
				onclick={openRefPicker}
				class="gap-1.5 text-xs"
			>
				<Link2 class="size-3.5" />
				<span>Insert reference</span>
			</Button>
			<Button
				variant="outline"
				size="sm"
				onclick={() => (bulkMode = !bulkMode)}
				class="gap-1.5 text-xs"
			>
				<FileText class="size-3.5" />
				<span>{bulkMode ? 'Single entry' : 'Bulk paste .env'}</span>
			</Button>
		</div>
	</div>

	{#if error}
		<div
			role="alert"
			class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs wrap-anywhere text-err"
		>
			{error}
		</div>
	{/if}
	{#if savedMsg}
		<div
			class="rounded-lg border border-ok/25 bg-ok-bg px-3 py-2 text-xs text-ok"
		>
			{savedMsg}
		</div>
	{/if}

	{#if refOpen}
		<form
			onsubmit={handleAddReference}
			class="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-card p-3 shadow-(--shadow-panel)"
		>
			<Input
				bind:value={refKey}
				placeholder="VAR_NAME"
				aria-label="Reference variable name"
				class="h-8 flex-1 font-mono text-xs sm:max-w-[180px]"
				required
			/>
			{#if refTargets.length === 0}
				<span class="text-xs text-muted-foreground">
					No other services in this project yet.
				</span>
			{:else}
				<select
					aria-label="Target service"
					bind:value={refTargetIdx}
					onchange={() => {
						refField = refTargets[refTargetIdx]?.fields[0] ?? ''
					}}
					class="h-8 rounded-md border border-input bg-background px-2 text-xs text-foreground"
				>
					{#each refTargets as t, i (t.target_id)}
						<option value={i}>{t.name} ({t.target_kind})</option>
					{/each}
				</select>
				<select
					aria-label="Reference field"
					bind:value={refField}
					class="h-8 rounded-md border border-input bg-background px-2 font-mono text-xs text-foreground"
				>
					{#each refTargets[refTargetIdx]?.fields ?? [] as f (f)}
						<option value={f}>{f}</option>
					{/each}
				</select>
				<Button
					type="submit"
					size="sm"
					class="h-8 text-xs"
					disabled={saving || !refKey.trim()}
				>
					Save reference
				</Button>
			{/if}
			<Button
				type="button"
				variant="ghost"
				size="sm"
				class="h-8 text-xs"
				onclick={() => (refOpen = false)}
			>
				Cancel
			</Button>
		</form>
	{/if}

	{#if bulkMode}
		<form
			onsubmit={handleBulkApply}
			class="space-y-3 rounded-xl border border-border bg-card p-4 shadow-(--shadow-panel)"
		>
			<Textarea
				bind:value={bulkText}
				rows={6}
				placeholder="PORT=3000&#10;DATABASE_URL=postgres://..."
				class="font-mono text-xs"
			/>
			<div class="flex justify-end gap-2">
				<Button
					type="button"
					variant="ghost"
					size="sm"
					onclick={() => (bulkMode = false)}
				>
					Cancel
				</Button>
				<Button type="submit" size="sm" disabled={saving || !bulkText.trim()}>
					{saving ? 'Saving…' : 'Merge & save'}
				</Button>
			</div>
		</form>
	{:else}
		<form
			onsubmit={handleAdd}
			class="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-card p-3 shadow-(--shadow-panel)"
		>
			<Input
				bind:value={newKey}
				placeholder="KEY"
				class="h-8 flex-1 font-mono text-xs sm:max-w-[200px]"
			/>
			<Input
				id="env-val-new"
				bind:value={newVal}
				placeholder="Value"
				aria-describedby={newVal.length > 0 && [...newVal].length < 4
					? 'env-val-short'
					: undefined}
				class="h-8 min-w-[200px] flex-1 font-mono text-xs"
			/>
			<label class="inline-flex items-center gap-1.5 px-1 text-xs text-fg2">
				<input
					type="checkbox"
					bind:checked={newRuntime}
					class="rounded border-input"
				/>
				Runtime
			</label>
			<label class="inline-flex items-center gap-1.5 px-1 text-xs text-fg2">
				<input
					type="checkbox"
					bind:checked={newBuildTime}
					class="rounded border-input"
				/>
				Build
			</label>
			<Button
				type="submit"
				size="sm"
				class="h-8 gap-1.5 text-xs"
				disabled={saving || !newKey.trim()}
			>
				<Plus class="size-3.5" />
				<span>Add</span>
			</Button>
		</form>
		{#if newVal.length > 0 && [...newVal].length < 4}
			<p id="env-val-short" class="text-xs text-warn">
				Shorter than 4 characters: this value is not masked in build and runtime
				logs.
			</p>
		{/if}
	{/if}

	<div
		class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)"
	>
		{#each items as item (`${item.source ?? 'app'}:${item.key}`)}
			<EnvVarRow
				name={item.key}
				revealedValue={revealedMap[item.key]}
				secret={true}
				source={item.reference
					? `${item.reference.target_name ?? item.reference.target_kind}.${item.reference.field}`
					: item.build_time && item.runtime
						? 'runtime + build'
						: item.build_time
							? 'build'
							: 'runtime'}
				onReveal={() => handleReveal(item)}
				onDelete={() => handleDelete(item.key)}
			/>
		{:else}
			<div class="px-4 py-8 text-center text-[13px] text-muted-foreground">
				No environment variables set for this service.
			</div>
		{/each}
	</div>
</div>
