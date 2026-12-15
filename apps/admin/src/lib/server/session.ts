import { dev } from '$app/environment';
import type { Cookies } from '@sveltejs/kit';

export const ADMIN_SESSION_COOKIE = 'ehub_admin_session';
export const ADMIN_SESSION_MAX_AGE = 60 * 60 * 24 * 7;

/**
 * The admin browser only holds an httpOnly session cookie. The SvelteKit server
 * exchanges it for gateway calls, keeping the bearer token out of client JS.
 */
export function setAdminSessionCookie(cookies: Cookies, token: string): void {
	cookies.set(ADMIN_SESSION_COOKIE, token, {
		path: '/',
		httpOnly: true,
		sameSite: 'lax',
		secure: !dev,
		maxAge: ADMIN_SESSION_MAX_AGE
	});
}

export function clearAdminSessionCookie(cookies: Cookies): void {
	cookies.delete(ADMIN_SESSION_COOKIE, { path: '/' });
}
