DROP POLICY IF EXISTS c2c_listings_select_policy ON c2c_listings;
CREATE POLICY c2c_listings_select_policy ON c2c_listings
    FOR SELECT USING (
        status = 'available'
        OR seller_id IN (SELECT id FROM c2c_sellers WHERE user_id = get_app_user_id())
    );

DROP POLICY IF EXISTS c2c_listings_insert_policy ON c2c_listings;
CREATE POLICY c2c_listings_insert_policy ON c2c_listings
    FOR INSERT WITH CHECK (
        seller_id IN (SELECT id FROM c2c_sellers WHERE user_id = get_app_user_id())
    );

DROP POLICY IF EXISTS c2c_listings_update_policy ON c2c_listings;
CREATE POLICY c2c_listings_update_policy ON c2c_listings
    FOR UPDATE
    USING (seller_id IN (SELECT id FROM c2c_sellers WHERE user_id = get_app_user_id()))
    WITH CHECK (seller_id IN (SELECT id FROM c2c_sellers WHERE user_id = get_app_user_id()));

DROP POLICY IF EXISTS c2c_listings_delete_policy ON c2c_listings;
CREATE POLICY c2c_listings_delete_policy ON c2c_listings
    FOR DELETE USING (
        seller_id IN (SELECT id FROM c2c_sellers WHERE user_id = get_app_user_id())
    );
