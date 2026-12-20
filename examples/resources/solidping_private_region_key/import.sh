# A private region key is imported with `org/slug`. The identity cannot be read
# back: set rotate_key = true after importing to generate a new key.
terraform import solidping_private_region_key.dc1 acme/paris-dc1
