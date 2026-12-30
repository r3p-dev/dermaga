declare global {
	namespace App {
		// The step of Add app, so that the browser's Back button goes back one step.
		interface PageState {
			step?: number
		}
	}
}

export {}
