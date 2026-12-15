import { dev } from '$app/environment';
import { env } from '$env/dynamic/private';
import { fail, redirect } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';
import {
	describeError,
	firebaseSignIn,
	syncFirebaseUser,
	validateSession
} from '$lib/server/gateway';
import { hasAdminRole } from '$lib/server/auth';
import { setAdminSessionCookie } from '$lib/server/session';

function devSessionsAllowed(): boolean {
	return dev || env.ALLOW_DEV_SESSION === 'true';
}

export const load: PageServerLoad = ({ locals }) => {
	if (locals.user && hasAdminRole(locals.user.roles)) {
		redirect(303, '/');
	}
	return {
		firebaseConfigured: Boolean(env.FIREBASE_API_KEY),
		devSessionsAllowed: devSessionsAllowed()
	};
};

async function adminSession(token: string): Promise<string | null> {
	const result = await validateSession(token);
	if (!result.valid || !result.user_id || !hasAdminRole(result.roles)) {
		return null;
	}
	return token;
}

export const actions: Actions = {
	firebase: async ({ request, cookies }) => {
		const form = await request.formData();
		const email = String(form.get('email') ?? '').trim();
		const password = String(form.get('password') ?? '');
		if (!email || !password) {
			return fail(400, { message: 'Enter your email and password.' });
		}
		try {
			const idToken = await firebaseSignIn(email, password);
			const synced = await syncFirebaseUser(idToken);
			if (!synced.session_token) {
				return fail(500, { message: 'The auth service did not return a session.' });
			}
			if (!(await adminSession(synced.session_token))) {
				return fail(403, {
					message: 'This account is not an admin. Ask an administrator to grant your role.'
				});
			}
			setAdminSessionCookie(cookies, synced.session_token);
		} catch (error) {
			return fail(401, { message: describeError(error) });
		}
		redirect(303, '/');
	},

	token: async ({ request, cookies }) => {
		if (!devSessionsAllowed()) {
			return fail(403, { message: 'Development sessions are disabled.' });
		}
		const form = await request.formData();
		const token = String(form.get('token') ?? '').trim();
		if (!token) {
			return fail(400, { message: 'Paste a session token.' });
		}
		try {
			if (!(await adminSession(token))) {
				return fail(403, { message: 'That session does not have an admin role.' });
			}
			setAdminSessionCookie(cookies, token);
		} catch (error) {
			return fail(401, { message: describeError(error) });
		}
		redirect(303, '/');
	}
};
