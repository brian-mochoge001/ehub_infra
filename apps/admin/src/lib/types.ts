export type Merchant = {
	id: string;
	owner_id: string;
	name: string;
	description: string;
	logo_url: string;
	banner_url: string;
	phone_number: string;
	email: string;
	address: string;
	is_active: boolean;
	verification_status: VerificationStatus;
	rating: number;
	review_count: number;
	created_at: string;
	updated_at: string;
};

export type VerificationStatus =
	| 'pending'
	| 'under_review'
	| 'documents_requested'
	| 'document_verified'
	| 'approved'
	| 'rejected'
	| 'suspended';

export type DocumentType = 'id_proof' | 'business_license' | 'tax_certificate' | 'permit' | 'other';

export type Document = {
	id: string;
	merchant_id: string;
	type: DocumentType;
	url: string;
	status: 'pending' | 'verified' | 'rejected';
	review_notes: string;
	reviewed_by: string;
	verified_at: string;
	created_at: string;
	updated_at: string;
};

export type Capability = {
	id: string;
	merchant_id: string;
	service_type: string;
	status: 'pending' | 'active' | 'suspended';
	reviewed_by: string;
	reviewed_at: string;
	review_note: string;
	created_at: string;
};

export type VerificationLog = {
	id: string;
	merchant_id: string;
	actor_id: string;
	old_status: string;
	new_status: string;
	reason: string;
	created_at: string;
};

export type VerificationQueueItem = {
	merchant: Merchant;
	document_count: number;
	pending_document_count: number;
	verified_document_count: number;
	rejected_document_count: number;
	last_document_at: string;
};

export type VerificationQueue = {
	items: VerificationQueueItem[];
	total: number;
};

export type VerificationReview = {
	merchant: Merchant;
	documents: Document[];
	capabilities: Capability[];
	logs: VerificationLog[];
};

export type IdentityVerificationStatus =
	| 'pending'
	| 'processing'
	| 'approved'
	| 'rejected'
	| 'cancelled'
	| 'expired'
	| 'superseded';

export type IdentityVerification = {
	id: string;
	user_id: string;
	status: IdentityVerificationStatus;
	document_type: string;
	document_number_masked: string;
	verified_full_name: string;
	date_of_birth: string;
	id_expiry_date: string;
	provider: string;
	name_match: boolean;
	rejection_reason: string;
	submitted_at: string;
	reviewed_at: string;
	verified_at: string;
	expires_at: string;
};

export type IdentityEvidence = {
	id: string;
	kind: 'front' | 'back' | 'selfie';
	content_type: string;
	byte_size: number;
	sha256: string;
	uploaded_at: string;
};

export type IdentityVerificationDetail = {
	verification: IdentityVerification;
	account_full_name: string;
	account_first_name: string;
	account_last_name: string;
	evidence: IdentityEvidence[];
};

export type IdentityQueue = {
	verifications: IdentityVerification[];
};

export type AdminUser = {
	id: string;
	roles: string[];
};
