export function label(value: string): string {
	return value.replaceAll('_', ' ');
}

export function formatDate(value: string): string {
	if (!value) return '—';
	const date = new Date(value);
	return Number.isNaN(date.getTime()) ? '—' : date.toLocaleDateString();
}

export function formatDateTime(value: string): string {
	if (!value) return '—';
	const date = new Date(value);
	return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString();
}

export function verificationBadgeClass(status: string): string {
	switch (status) {
		case 'approved':
		case 'document_verified':
			return 'bg-emerald-50 text-emerald-700';
		case 'under_review':
			return 'bg-blue-50 text-blue-700';
		case 'pending':
		case 'documents_requested':
			return 'bg-amber-50 text-amber-700';
		case 'rejected':
		case 'suspended':
			return 'bg-red-50 text-red-700';
		default:
			return 'bg-slate-100 text-slate-700';
	}
}

export function identityBadgeClass(status: string): string {
	switch (status) {
		case 'approved':
			return 'bg-emerald-50 text-emerald-700';
		case 'processing':
			return 'bg-blue-50 text-blue-700';
		case 'pending':
			return 'bg-amber-50 text-amber-700';
		case 'rejected':
		case 'expired':
			return 'bg-red-50 text-red-700';
		case 'cancelled':
		case 'superseded':
			return 'bg-slate-100 text-slate-700';
		default:
			return 'bg-slate-100 text-slate-700';
	}
}

export function documentBadgeClass(status: string): string {
	switch (status) {
		case 'verified':
			return 'bg-emerald-50 text-emerald-700';
		case 'rejected':
			return 'bg-red-50 text-red-700';
		default:
			return 'bg-amber-50 text-amber-700';
	}
}

export function capabilityBadgeClass(status: string): string {
	switch (status) {
		case 'active':
			return 'bg-emerald-50 text-emerald-700';
		case 'suspended':
			return 'bg-red-50 text-red-700';
		default:
			return 'bg-amber-50 text-amber-700';
	}
}
