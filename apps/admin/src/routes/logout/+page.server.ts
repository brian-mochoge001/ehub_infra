import { redirect } from '@sveltejs/kit';
import type { Actions } from './$types';
import { clearAdminSessionCookie } from '$lib/server/session';

export const actions: Actions = {
	default: ({ cookies }) => {
		clearAdminSessionCookie(cookies);
		redirect(303, '/login');
	}
};
