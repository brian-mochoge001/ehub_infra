export function formatDate(value: string): string {
	if (!value) {
		return '—';
	}
	const date = new Date(value.length <= 10 ? `${value}T00:00:00Z` : value);
	if (Number.isNaN(date.getTime())) {
		return value;
	}
	return new Intl.DateTimeFormat('en-KE', {
		day: 'numeric',
		month: 'short',
		year: 'numeric',
		timeZone: 'UTC'
	}).format(date);
}

export function formatDateTime(value: string): string {
	if (!value) {
		return '—';
	}
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) {
		return value;
	}
	return new Intl.DateTimeFormat('en-KE', {
		day: 'numeric',
		month: 'short',
		hour: '2-digit',
		minute: '2-digit',
		hour12: false,
		timeZone: 'UTC'
	}).format(date);
}

export function formatMoney(value: number, currency = 'KES'): string {
	return new Intl.NumberFormat('en-KE', {
		style: 'currency',
		currency,
		maximumFractionDigits: 0
	}).format(value || 0);
}

/** Dispatch serializes decimal amounts as strings. */
export function formatAmount(value: string | undefined, currency = 'KES'): string {
	const amount = Number.parseFloat(value ?? '');
	return formatMoney(Number.isFinite(amount) ? amount : 0, currency || 'KES');
}

export function todayISO(): string {
	return new Date().toISOString().slice(0, 10);
}

export function addDaysISO(days: number): string {
	const date = new Date();
	date.setUTCDate(date.getUTCDate() + days);
	return date.toISOString().slice(0, 10);
}

export function statusTone(status: string): string {
	switch (status) {
		case 'published':
		case 'confirmed':
		case 'completed':
		case 'delivered':
			return 'bg-emerald-50 text-emerald-700';
		case 'pending':
		case 'paused':
		case 'requested':
		case 'assigned':
			return 'bg-amber-50 text-amber-700';
		case 'picked_up':
			return 'bg-sky-50 text-sky-700';
		case 'out_for_delivery':
			return 'bg-indigo-50 text-indigo-700';
		case 'declined':
		case 'cancelled':
			return 'bg-red-50 text-red-700';
		default:
			return 'bg-slate-100 text-slate-600';
	}
}
