# Pharmacy POS - Frequently Asked Questions

## General Questions

### What is Pharmacy POS?
Pharmacy POS is a comprehensive point-of-sale system designed specifically for pharmacy operations. It helps pharmacies manage sales, inventory, customers, and financial reporting in one integrated solution.

### Who is Pharmacy POS for?
Pharmacy POS is ideal for:
- Independent pharmacies
- Small to medium-sized pharmacy chains
- Rural or underserved areas seeking affordable solutions
- Pharmacies looking for open-source alternatives

### Is Pharmacy POS free?
Yes, Pharmacy POS is released under the MIT License, making it completely free to use, modify, and distribute. However, we encourage donations to support ongoing development.

## Technical Questions

### What operating systems does it support?
Pharmacy POS supports:
- Windows 10/11
- macOS 10.15+
- Ubuntu 20.04+ and other Linux distributions

### Does it work offline?
Yes, Pharmacy POS works completely offline with a local SQLite database. All data is stored locally on your computer.

### How secure is the data?
Pharmacy POS includes several security features:
- Passwords are hashed using bcrypt
- Session management with automatic timeouts
- Data encryption for sensitive information
- Role-based access control
- Audit logging of all user activities

### What kind of database does it use?
Pharmacy POS uses SQLite, a lightweight, serverless database that stores all data locally on your computer.

## Usage Questions

### How do I create a new user account?
1. Log in as an administrator
2. Navigate to "Users" section
3. Click "Add user"
4. Enter username, full name, and password
5. Assign appropriate role (Admin, Pharmacist, or Cashier)
6. Save the new user

### How do I process a sale?
1. Go to Point of Sale screen
2. Add items using search or barcode scanner
3. Enter quantities
4. Apply discounts if needed
5. Select payment method
6. Complete the transaction

### Can I manage inventory?
Yes, Pharmacy POS includes full inventory management:
- Track stock levels
- Set reorder points
- Monitor expiry dates
- Adjust inventory manually
- Generate inventory reports

### How do I generate reports?
1. Navigate to "Reports" section
2. Select desired report type
3. Set date range
4. Choose output format (PDF, CSV, or screen view)
5. Generate and export the report

## System Requirements

### Minimum System Requirements
- Operating System: Windows 10/11, macOS 10.15+, Ubuntu 20.04+
- RAM: 4GB minimum
- Processor: 2GHz or faster
- Disk Space: 500MB available space
- Display: 1024x768 resolution minimum

### Recommended System Requirements
- Operating System: Windows 11, macOS 12+, Ubuntu 22.04+
- RAM: 8GB minimum
- Processor: Quad-core 3GHz or faster
- Disk Space: 1GB+ available space
- Display: 1920x1080 resolution recommended

## Security & Compliance

### Is it HIPAA compliant?
Pharmacy POS provides a secure platform that can be used in HIPAA environments, but specific compliance depends on how the system is implemented and maintained by individual organizations. We recommend consulting with legal advisors for specific compliance requirements.

### How are passwords handled?
Passwords are securely hashed using bcrypt with salted hashes. No plain text passwords are stored anywhere in the system.

### What about data backup?
Pharmacy POS automatically creates daily backups of your database. You can also manually create backups and restore from previous versions.

## Support & Development

### Where can I get help?
- GitHub Issues: https://github.com/your-repo/pharmacy-pos/issues
- Email support@pharmacypos.com
- Community forums (coming soon)

### How do I contribute?
We welcome contributions! Please see our CONTRIBUTING.md file for details on how to contribute code, documentation, or report issues.

### Is there a mobile app?
Currently, Pharmacy POS is a desktop application only. We are considering mobile versions for future releases based on user feedback.

### Can I customize the interface?
Yes, the interface supports theme customization and can be adapted to meet specific pharmacy needs through configuration options.

## Troubleshooting

### Application won't start
- Check system requirements
- Ensure no other instances are running
- Try restarting your computer
- Check for antivirus interference

### Data not saving
- Verify sufficient disk space
- Check file permissions
- Ensure no database corruption
- Restore from backup if needed

### Performance issues
- Close unnecessary applications
- Restart the application
- Consider upgrading hardware
- Contact support if issues persist

## Updates & Versioning

### How do I update?
Updates are released periodically. Check our website or GitHub repository for new releases. Manual updates may be required.

### What is the version numbering scheme?
We follow semantic versioning (MAJOR.MINOR.PATCH):
- MAJOR: Breaking changes
- MINOR: New features, backward compatible
- PATCH: Bug fixes and minor improvements

## License & Terms

### What license does it use?
Pharmacy POS is released under the MIT License, which allows for free use, modification, and distribution with minimal restrictions.

### Can I sell this software?
Yes, you can distribute or sell Pharmacy POS as long as you comply with the MIT License terms. You must include the original copyright notice and license text.