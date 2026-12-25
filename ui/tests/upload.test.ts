import { describe, expect, test } from 'bun:test'
import { isPartialUnpackError } from '../src/lib/upload.js'

describe('isPartialUnpackError', () => {
	test('pre-check archive refusals report nothing was written (not partial)', () => {
		expect(
			isPartialUnpackError(
				'unpacking: entry "../evil" refused: it has a ".." part'
			)
		).toBe(false)
		expect(
			isPartialUnpackError(
				'unpacking: path "/etc/passwd" refused: it is absolute'
			)
		).toBe(false)
		expect(
			isPartialUnpackError('unpacking: not a gzip file: gzip: invalid header')
		).toBe(false)
		expect(isPartialUnpackError('unpacking: unknown format "zip"')).toBe(false)
		expect(
			isPartialUnpackError(
				'unpacking: file name "../bad" refused: it must be a plain name'
			)
		).toBe(false)
		expect(
			isPartialUnpackError('unpacking: reading the archive: unexpected EOF')
		).toBe(false)
	})

	test('failures while writing stay marked as possibly partial', () => {
		expect(
			isPartialUnpackError(
				'unpacking: writing data/tile.png: no space left on device'
			)
		).toBe(true)
		expect(
			isPartialUnpackError('unpacking: replacing data/a.txt: permission denied')
		).toBe(true)
		expect(
			isPartialUnpackError(
				'unpacking: creating folder sub: a file of that name is in the way'
			)
		).toBe(true)
		expect(
			isPartialUnpackError(
				'unpacking: stopped: 100 bytes free on the disk, 1000 must stay free (DISK)'
			)
		).toBe(true)
	})
})
