# Security Policy

## Supported Versions

The following versions of Pharmacy POS are currently supported with security updates:

| Version | Supported          |
| ------- | ------------------ |
| 1.0.1   | :white_check_mark: |
| 1.0.0   | :white_check_mark: |
| < 1.0.0 | :x:                |

## Reporting a Vulnerability

If you discover a security vulnerability in Pharmacy POS, please follow these steps:

### 1. **Do Not Publicly Disclose**
- Do not create public issues or pull requests
- Do not discuss the vulnerability in forums or social media

### 2. **Contact Us Securely**
Send an email to: security@pharmacypos.com

Include in your report:
- A clear description of the vulnerability
- Steps to reproduce the issue
- Potential impact assessment
- Your contact information (optional)

### 3. **What to Expect**
- You'll receive an acknowledgment within 48 hours
- We'll investigate and respond within 5 business days
- We'll work with you to develop a fix
- Once fixed, we'll release a security patch

## Security Features

### Authentication & Authorization
- Password hashing using bcrypt with salted hashes
- Session management with automatic timeouts
- Role-based access control (Admin, Pharmacist, Cashier)
- Secure token handling

### Data Protection
- All sensitive data is encrypted at rest
- Database connections are secured
- No plain text passwords or sensitive information stored
- Audit logging of user activities

### Network Security
- No network communication required for offline operation
- When using API mode, secure HTTP connections
- Proper input validation and sanitization

## Known Limitations

### Offline Operation
The desktop application works completely offline but:
- Cloud synchronization features are not available
- Manual backup is required for data protection

### Platform Security
Security measures are implemented at the application level:
- Platform-specific security depends on OS security
- Users should maintain their system security practices

## Security Updates

### Release Cycle
- Security patches are released as needed
- Major version releases include security improvements
- Patch releases address specific vulnerabilities

### Update Process
1. Check for new versions on our GitHub releases page
2. Download the latest version
3. Backup your data before updating
4. Install the new version
5. Verify functionality

## Best Practices

### For Administrators
- Regularly update to the latest version
- Monitor audit logs for suspicious activities
- Implement proper user access controls
- Schedule regular backups

### For All Users
- Use strong passwords
- Keep the application updated
- Report any unusual behavior
- Follow security best practices

## Compliance

Pharmacy POS provides a secure platform that can be used in regulated environments, but specific compliance requirements (such as HIPAA) depend on how the system is implemented and maintained by individual organizations.

We recommend consulting with legal advisors for specific compliance requirements.