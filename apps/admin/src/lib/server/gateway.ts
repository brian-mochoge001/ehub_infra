import { env } from '$env/dynamic/private';

const defaultGateway = 'http://127.0.0.1:9010/api/v1/gateway';
const gatewayBase = (env.GATEWAY_URL || defaultGateway).replace(/\/$/, '');

export class GatewayError extends Error {
	status: number;
	details: unknown;

	constructor(message: string, status = 500, details: unknown = null) {
		super(message);
		this.name = 'GatewayError';
		this.status = status;
		this.details = details;
	}
}

type GatewayOptions = {
	token?: string;
	method?: string;
	body?: unknown;
};

/**
 * The only server-side HTTP client in the admin app. Every call goes through
 * the gateway; the app never talks to a service directly or to Postgres.
 */
export async function gateway<T>(path: string, options: GatewayOptions = {}): Promise<T> {
	const headers: Record<string, string> = { Accept: 'application/json' };
	if (options.token) {
		headers.Authorization = `Bearer ${options.token}`;
	}
	let body: string | undefined;
	if (options.body !== undefined) {
		headers['Content-Type'] = 'application/json';
		body = JSON.stringify(options.body);
	}

	let response: Response;
	try {
		response = await fetch(`${gatewayBase}${path}`, {
			method: options.method ?? (body === undefined ? 'GET' : 'POST'),
			headers,
			body,
			cache: 'no-store'
		});
	} catch (error) {
		throw new GatewayError('The gateway is unavailable. Is it running on port 9010?', 503, error);
	}

	const text = await response.text();
	let data: unknown = null;
	if (text) {
		try {
			data = JSON.parse(text);
		} catch {
			data = text;
		}
	}

	if (!response.ok) {
		const record = data as Record<string, unknown> | null;
		const message =
			(typeof record?.error === 'string' && record.error) ||
			(typeof record?.message === 'string' && record.message) ||
			`Gateway request failed (${response.status})`;
		throw new GatewayError(message, response.status, data);
	}

	return data as T;
}

/**
 * Binary gateway reads are only used by the admin evidence proxy. The browser
 * never receives the gateway URL or token; the server attaches the admin
 * session and streams the private image with no-store headers.
 */
export async function gatewayBytes(
	path: string,
	token: string
): Promise<{ contentType: string; data: ArrayBuffer }> {
	let response: Response;
	try {
		response = await fetch(`${gatewayBase}${path}`, {
			headers: { Authorization: `Bearer ${token}` },
			cache: 'no-store'
		});
	} catch (error) {
		throw new GatewayError('The gateway is unavailable. Is it running on port 9010?', 503, error);
	}

	if (!response.ok) {
		const text = await response.text().catch(() => '');
		let data: unknown = text;
		try {
			data = text ? JSON.parse(text) : null;
		} catch {
			// Keep the text body for diagnostics.
		}
		const record = data as Record<string, unknown> | null;
		const message =
			(typeof record?.error === 'string' && record.error) ||
			(typeof record?.message === 'string' && record.message) ||
			`Gateway evidence request failed (${response.status})`;
		throw new GatewayError(message, response.status, data);
	}

	return {
		contentType: response.headers.get('content-type') || 'application/octet-stream',
		data: await response.arrayBuffer()
	};
}

export type SessionValidation = {
	valid: boolean;
	user_id: string;
	roles: string[];
};

export function validateSession(token: string): Promise<SessionValidation> {
	return gateway<SessionValidation>('/auth/validate', {
		method: 'POST',
		body: { token }
	});
}

/**
 * Exchanges a Firebase email/password for an eHub session token. The admin app
 * never requests a privileged role; it checks the database-assigned roles after
 * the exchange and refuses to store a session for a non-admin.
 */
export async function firebaseSignIn(email: string, password: string): Promise<string> {
	const apiKey = env.FIREBASE_API_KEY;
	if (!apiKey) {
		throw new GatewayError(
			'Firebase sign-in is not configured. Set FIREBASE_API_KEY or use a development session token.',
			500
		);
	}

	const response = await fetch(
		`https://identitytoolkit.googleapis.com/v1/accounts:signInWithPassword?key=${encodeURIComponent(apiKey)}`,
		{
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ email, password, returnSecureToken: true })
		}
	);
	const data = (await response.json().catch(() => null)) as { idToken?: string } | null;
	if (!response.ok || !data?.idToken) {
		throw new GatewayError('Email or password is incorrect.', 401);
	}
	return data.idToken;
}

export type SyncResult = {
	user_id: string;
	email: string;
	roles: string[];
	session_token: string;
};

export function syncFirebaseUser(idToken: string): Promise<SyncResult> {
	return gateway<SyncResult>('/auth/sync', {
		method: 'POST',
		body: { id_token: idToken, role: 'user', include_session_token: true }
	});
}

export function describeError(error: unknown): string {
	if (error instanceof GatewayError) {
		return error.message;
	}
	if (error instanceof Error) {
		return error.message;
	}
	return 'Something went wrong.';
}
