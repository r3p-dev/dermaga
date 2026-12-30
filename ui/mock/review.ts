import { mount } from 'svelte'
import ReviewApp from './ReviewApp.svelte'

const target = document.getElementById('app')
if (target) {
	mount(ReviewApp, { target })
}
