import { dev } from '$app/environment';
import type { Cookies } from '@sveltejs/kit';

export const SESSION_COOKIE = 'ehub_session';
export const SESSION_MAX_AGE = 60 * 60 * 24 * 7;

/**
 * The browser only ever holds an httpOnly session cookie. The SvelteKit server
 * exchanges it for gateway calls, which keeps the bearer token out of client
 * JavaScript and out of the browser's local storage.
 */
export function setSessionCookie(cookies: Cookies, token: string): void {
	cookies.set(SESSION_COOKIE, token, {
		path: '/',
		httpOnly: true,
		sameSite: 'lax',
		secure: !dev,
		maxAge: SESSION_MAX_AGE
	});
}

export function clearSessionCookie(cookies: Cookies): void {
	cookies.delete(SESSION_COOKIE, { path: '/' });
}
