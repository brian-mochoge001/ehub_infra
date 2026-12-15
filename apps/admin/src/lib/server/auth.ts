import { error, redirect } from '@sveltejs/kit';
import type { Cookies } from '@sveltejs/kit';
import type { AdminUser } from '$lib/types';
import { ADMIN_SESSION_COOKIE } from './session';

const adminRoles = new Set(['admin', 'executive_admin']);

export function hasAdminRole(roles: string[] | null | undefined): boolean {
	return (roles ?? []).some((role) => adminRoles.has(role));
}

export function requireAdmin(
	locals: { user: AdminUser | null },
	cookies: Cookies
): string {
	if (!locals.user) {
		redirect(303, '/login');
	}
	if (!hasAdminRole(locals.user.roles)) {
		error(403, 'Admin access is required for this console.');
	}
	const token = cookies.get(ADMIN_SESSION_COOKIE);
	if (!token) {
		redirect(303, '/login');
	}
	return token;
}
