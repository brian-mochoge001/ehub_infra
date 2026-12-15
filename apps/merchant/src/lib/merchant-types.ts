export type StaffRole = 'manager' | 'cashier' | 'delivery';
export type StaffStatus = 'invited' | 'active' | 'suspended';

export type ManagedMerchant = {
	merchant: Merchant;
	access_role: 'owner' | StaffRole;
	is_owner: boolean;
	permissions: string[];
};

export type MerchantStaff = {
	id: string;
	merchant_id: string;
	user_id: string;
	role: StaffRole;
	status: StaffStatus;
	is_active: boolean;
	invited_by: string;
	invitation_token?: string;
	accepted_at: string | null;
	created_at: string;
	updated_at: string;
	permissions: string[];
};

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
	verification_status: 'pending' | 'under_review' | 'documents_requested' | 'document_verified' | 'approved' | 'rejected' | 'suspended';
	rating: number;
	review_count: number;
	created_at: string;
	updated_at: string;
};

export type Capability = {
	id: string;
	merchant_id: string;
	service_type: string; // 'efood', 'estay', 'egrocery', 'elaundry', 'ehealth', etc.
	status: 'pending' | 'active' | 'suspended';
	reviewed_by: string;
	reviewed_at: string;
	review_note: string;
	created_at: string;
};

export type DocumentType = 'id_proof' | 'business_license' | 'tax_certificate' | 'permit' | 'other';

export type MerchantDocument = {
	id: string;
	merchant_id: string;
	type: DocumentType;
	url: string;
	status: 'pending' | 'verified' | 'rejected';
	review_notes: string | null;
	reviewed_by: string;
	verified_at: string | null;
	created_at: string;
	updated_at: string;
};
