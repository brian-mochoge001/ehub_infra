-- Merchant Service Schema

CREATE TYPE merchant_verification_status AS ENUM (
    'pending', 
    'under_review',
    'documents_requested',
    'document_verified', 
    'approved', 
    'rejected', 
    'suspended'
);

CREATE TYPE document_type AS ENUM (
    'id_proof', 
    'business_license', 
    'tax_certificate', 
    'permit', 
    'other'
);

CREATE TABLE IF NOT EXISTS merchants (
    id TEXT PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT,
    logo_url TEXT,
    banner_url TEXT,
    phone_number TEXT,
    email TEXT,
    address TEXT,
    is_active BOOLEAN DEFAULT TRUE,
    verification_status merchant_verification_status DEFAULT 'pending',
    rating NUMERIC(2, 1) DEFAULT 0.0,
    review_count INTEGER DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- Multi-service capability enrollment (e.g. efood, estay, egrocery, elaundry, ehealth)
CREATE TABLE IF NOT EXISTS merchant_capabilities (
    id TEXT PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id TEXT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    service_type TEXT NOT NULL, -- 'efood', 'estay', 'egrocery', 'elaundry', 'ehealth', etc.
    status TEXT NOT NULL DEFAULT 'pending', -- 'pending', 'active', 'suspended'
    metadata JSONB DEFAULT '{}',
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(merchant_id, service_type)
);

CREATE TABLE IF NOT EXISTS merchant_documents (
    id TEXT PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id TEXT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    type document_type NOT NULL,
    url TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    review_notes TEXT,
    verified_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS merchant_staff (
    id TEXT PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id TEXT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'manager', -- 'manager', 'cashier', 'delivery'
    permissions JSONB DEFAULT '{}',
    is_active BOOLEAN DEFAULT TRUE,
    invited_by TEXT,
    invitation_token TEXT UNIQUE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(merchant_id, user_id)
);

CREATE TABLE IF NOT EXISTS merchant_verification_logs (
    id TEXT PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id TEXT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    actor_id TEXT NOT NULL,
    old_status merchant_verification_status,
    new_status merchant_verification_status NOT NULL,
    reason TEXT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
